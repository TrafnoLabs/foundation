// Package workflowhooks is a workflow's webhook (forge 50a-3): POST
// /hooks/wf/<tenant>.<workflow>.<secret> starts a run of a published,
// active workflow whose trigger is trigger.webhook, as the workflows app,
// with what was posted as its trigger data. The secret is the workflow's
// hookSecret, made when it is published; calls are rate limited per
// workflow in the tenant's KV, and an Idempotency-Key header makes a
// repeated call start one run.
package workflowhooks

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("workflows").Tags("hooks")

// Path is where hooks are served, outside /api/v1.
const Path = "/hooks/wf/"

// App is the workflows app, whose principal starts the runs.
const App = "workflows"

// MaxBody is the most a call may post.
const MaxBody = 256 << 10

// Deps are what hooks read and write through.
type Deps struct {
	Records   data.Deps
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

// Register adds the hook route to router.
func Register(router gin.IRouter, deps func() Deps) {
	router.POST(Path+":token", func(c *gin.Context) { serve(c, deps()) })
}

var idempotency = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Parse splits a hook token into its tenant, workflow and secret.
func Parse(token string) (tenant uint64, workflow, secret string, ok bool) {
	parts := strings.SplitN(token, ".", 3)
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return 0, "", "", false
	}
	t, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil || t == 0 {
		return 0, "", "", false
	}
	if _, err := strconv.ParseUint(parts[1], 10, 64); err != nil {
		return 0, "", "", false
	}
	return t, parts[1], parts[2], true
}

func serve(c *gin.Context, d Deps) {
	ctx := c.Request.Context()
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	gone := func() { c.JSON(http.StatusNotFound, gin.H{"error": "there is no such hook"}) }
	tenant, id, secret, ok := Parse(c.Param("token"))
	if !ok {
		gone()
		return
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
	wf := get(as, d, "wfWorkflow", id)
	if wf == nil {
		gone()
		return
	}
	var want, kind string
	var active bool
	_ = json.Unmarshal(wf["hookSecret"], &want)
	_ = json.Unmarshal(wf["triggerKind"], &kind)
	_ = json.Unmarshal(wf["active"], &active)
	if want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(secret)) != 1 || kind != "trigger.webhook" {
		gone()
		return
	}
	if !active || authz.HeldWhy(tenant, App) != "" {
		c.JSON(http.StatusConflict, gin.H{"error": "the workflow is turned off"})
		return
	}
	if d.JetStream != nil {
		js, err := d.JetStream(ctx, tenant)
		if err == nil {
			var kv jetstream.KeyValue
			kv, err = calendarbook.RateBucket(ctx, js, fmt.Sprintf("wf_hook_rate_%d", tenant), "workflow webhooks' rate limits (forge 50a-3)")
			if err == nil {
				var allowed bool
				var wait time.Duration
				allowed, wait, err = calendarbook.Take(ctx, kv, id, 5, 50, now())
				if err == nil && !allowed {
					c.Header("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
					c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many calls; try again later"})
					return
				}
			}
		}
		if err != nil {
			log.Error(ctx, log.Wrap(err), "cannot read a webhook's rate limit")
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "try again in a minute"})
			return
		}
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, MaxBody+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "the body cannot be read"})
		return
	}
	if len(raw) > MaxBody {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "the body is over 256 KB"})
		return
	}
	trigger := map[string]any{"contentType": c.ContentType(), "query": query(c)}
	var body any
	if json.Unmarshal(raw, &body) != nil {
		if c.ContentType() == "application/x-www-form-urlencoded" {
			form := map[string]any{}
			if vals, err := url.ParseQuery(string(raw)); err == nil {
				for k, v := range vals {
					form[k] = v[0]
				}
			}
			body = form
		} else {
			body = string(raw)
		}
	}
	trigger["body"] = body
	run := strconv.FormatUint(features.NewTSID(), 10)
	if k := c.GetHeader("Idempotency-Key"); idempotency.MatchString(k) {
		run = id + "-h-" + k
	}
	args, _ := json.Marshal(map[string]any{"workflow": id, "trigger": trigger, "mode": "trigger"})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: as, ID: "hook-" + run, Type: "workflows.execution.start", Target: run, Args: args})
	if res.Common.Code >= 300 {
		if strings.Contains(res.Common.Message, "already") {
			c.JSON(http.StatusAccepted, gin.H{"run": run, "repeated": true})
			return
		}
		c.JSON(http.StatusConflict, gin.H{"error": res.Common.Message})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"run": run})
}

func query(c *gin.Context) map[string]any {
	out := map[string]any{}
	for k, v := range c.Request.URL.Query() {
		if len(v) == 1 {
			out[k] = v[0]
		} else {
			out[k] = v
		}
	}
	return out
}

func get(args features.ServiceArgs, d Deps, entity, id string) data.Record {
	raw, _ := json.Marshal(id)
	res, err := data.Find(args, d.Records, data.Query{Entity: entity, Where: map[string]json.RawMessage{"_id": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return nil
	}
	return res.Records[0]
}
