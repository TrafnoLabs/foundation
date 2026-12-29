package cognitionnodes

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Node type IDs of in-run fork and join (forge 49d-1).
const (
	StartGraph = "flow.start"
	Await      = "flow.await"
	Parallel   = "flow.parallel"
)

// startGraph runs graph id from its On call in the background, on a
// context derived from x's run, and gives its handle.
func startGraph(x *cognition.Exec, id string, inputs cognition.Values) *cognition.Pending {
	return cognition.Launch(x, "graph:"+id, func(args features.ServiceArgs) (cognition.Values, error) {
		return x.Start(cognition.Start{ServiceArgs: args, GraphID: id, Event: cognition.EventCall, Inputs: inputs, Host: x.Host})
	})
}

// signaturePins are a callConfig's pins, as Call graph reads them.
func signaturePins(config json.RawMessage) (callConfig, error) {
	var c callConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &c); err != nil {
			return c, err
		}
	}
	for i := range c.Inputs {
		c.Inputs[i].Exec = false
	}
	for i := range c.Outputs {
		c.Outputs[i].Exec, c.Outputs[i].Optional = false, false
	}
	return c, nil
}

// normalizeSignature keeps a callConfig's signature in step with its graph.
func normalizeSignature(n cognition.Normalizing) (json.RawMessage, error) {
	var raw map[string]any
	if len(n.Config) > 0 {
		if err := json.Unmarshal(n.Config, &raw); err != nil {
			return nil, err
		}
	}
	if raw == nil {
		raw = map[string]any{}
	}
	delete(raw, "inputs")
	delete(raw, "outputs")
	if g, _ := raw["graph"].(string); g != "" {
		gr, ok := n.Graph(g)
		if !ok {
			return nil, fmt.Errorf("there is no graph %q to run", g)
		}
		in, out := n.Signature(gr)
		raw["inputs"], raw["outputs"] = in, out
	}
	return json.Marshal(raw)
}

type awaitConfig struct {
	Count   int     `json:"count"`
	Need    string  `json:"need"`
	Timeout float64 `json:"timeoutSeconds"`
}

type parallelConfig struct {
	callConfig
	Limit int `json:"limit"`
}

const (
	itemPin  = "item"
	indexPin = "index"
)

func contributeParallel(reg *extensions.Registry) {
	node(reg, 160, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: StartGraph},
		Title:      "Start graph",
		Category:   "Flow",
		Description: "Starts another graph from its On call with these inputs in the background and continues at once, giving a handle that Await collects. " +
			"The graph runs as this run's principal, sandboxed or dry when this run is, and ends with this run: a run that ends, fails or is cancelled cancels what it started, and Await cancels what it leaves unfinished. " +
			"Its pins follow the started graph's signature, as Call graph's do. Several Start graphs before one Await run side by side and take the time of the slowest. To run something else in the background (a tool, a model call), start a function graph that does it, or use Start tool.",
		Example:  "Start graph Research company for each of three companies, then Await all three",
		Examples: cognition.ConfigExample(StartGraph, `{"graph":"fn-research"}`),
		Tags:     []string{"parallel", "fork", "background", "async"},
		Effects:  true,
		Config: json.RawMessage(`{"type":"object","properties":{"graph":{"type":"string","title":"Graph","description":"The id of the graph to start"},
			"inputs":{"type":"array","title":"Inputs","readOnly":true},"outputs":{"type":"array","title":"Outputs","readOnly":true}}}`),
		PinsFor: func(config json.RawMessage) (cognition.Pins, error) {
			c, err := signaturePins(config)
			if err != nil {
				return cognition.Pins{}, err
			}
			return cognition.Pins{
				In: append([]cognition.Pin{cognition.ExecPin(cognition.Then, "")}, c.Inputs...),
				Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
					cognition.DataPin("handle", "Handle", cognition.PendingType, "The started run, for Await")},
			}, nil
		},
		Normalize: normalizeSignature,
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c callConfig
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			if c.Graph == "" {
				return nil, "", fmt.Errorf("Start graph names no graph")
			}
			return cognition.Values{"handle": startGraph(x, c.Graph, in)}, cognition.Then, nil
		},
	})

	node(reg, 161, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: Await},
		Title:      "Await",
		Category:   "Flow",
		Description: "Waits for work Start graph or Start tool began: all of it (Need all) or the first to end (Need any), at most Timeout seconds (none: as long as the run may last). " +
			"It leaves by Then when what it needs has ended, else by Timed out; either way it cancels the work still running, so nothing outlives the Await. " +
			"Results holds one {done, outputs, error} per handle in order (Handle 1, Handle 2, …, then the Handles list); a failed branch is an error there, never a failed run. First is the index of the first to end.",
		Example:  "Await all three research runs for at most 120 seconds, then summarize their outputs",
		Examples: cognition.ConfigExample(Await, `{"count":3,"need":"all","timeoutSeconds":120}`),
		Tags:     []string{"parallel", "join", "async"},
		Effects:  true,
		Config: json.RawMessage(`{"type":"object","properties":{"count":{"type":"integer","title":"Handles","description":"How many Handle inputs it has","min":1,"max":16},
			"need":{"type":"string","title":"Need","enum":["all","any"],"description":"all waits for every handle, any for the first to end"},
			"timeoutSeconds":{"type":"number","title":"Timeout","description":"Seconds to wait at most when Timeout is unconnected; 0 waits as long as the run may last","min":0}}}`),
		PinsFor: func(config json.RawMessage) (cognition.Pins, error) {
			var c awaitConfig
			if len(config) > 0 {
				if err := json.Unmarshal(config, &c); err != nil {
					return cognition.Pins{}, err
				}
			}
			c.Count = min(max(c.Count, 1), 16)
			in := []cognition.Pin{cognition.ExecPin(cognition.Then, "")}
			for i := range c.Count {
				in = append(in, cognition.Pin{ID: fmt.Sprintf("handle%d", i+1), Name: fmt.Sprintf("Handle %d", i+1), Type: cognition.Any, Optional: true,
					Description: "A handle from Start graph or Start tool"})
			}
			in = append(in,
				cognition.Pin{ID: "handles", Name: "Handles", Type: cognition.Any, Optional: true, Description: "More handles, a list (a For each's collected starts)"},
				cognition.Pin{ID: "timeout", Name: "Timeout", Type: "number", Optional: true, Description: "Seconds to wait at most; the config's when unconnected"})
			return cognition.Pins{In: in, Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("timedOut", "Timed out"),
				cognition.DataPin("results", "Results", "json", "One {done, outputs, error} per handle, in order"),
				cognition.DataPin("outputs", "Outputs", "json", "Each handle's outputs in order, null for one that failed or did not end"),
				cognition.DataPin("first", "First", "number", "The index of the first handle to end, -1 when none did"),
				cognition.DataPin("failed", "Failed", "number", "How many of the handles that ended failed"),
			}}, nil
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c awaitConfig
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			var list []*cognition.Pending
			for i := range min(max(c.Count, 1), 16) {
				if v := in[fmt.Sprintf("handle%d", i+1)]; v != nil {
					ps, err := cognition.PendingsOf(v)
					if err != nil {
						return nil, "", fmt.Errorf("Await's Handle %d: %w", i+1, err)
					}
					list = append(list, ps...)
				}
			}
			if v := in["handles"]; v != nil {
				ps, err := cognition.PendingsOf(v)
				if err != nil {
					return nil, "", fmt.Errorf("Await's Handles: %w", err)
				}
				list = append(list, ps...)
			}
			if len(list) == 0 {
				return nil, "", fmt.Errorf("Await has no handles")
			}
			timeout := c.Timeout
			if v, ok := in["timeout"]; ok && v != nil {
				n, err := cognition.Get[float64](in, "timeout")
				if err != nil {
					return nil, "", fmt.Errorf("Await's Timeout must be a number, not %v", v)
				}
				timeout = n
			}
			return await(x, list, c.Need == "any", timeout)
		},
	})

	node(reg, 162, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: Parallel},
		Title:      "Parallel",
		Category:   "Flow",
		Description: "Runs a graph once per item of a list, side by side (at most Limit at once), and gives their outputs in the items' order. " +
			"The graph's inputs Item and Index get each item and its index; its other inputs are this node's, the same for every run. " +
			"Each run is the graph's own, as this run's principal, sandboxed or dry when this run is. A failed run cancels the rest and fails this one, unless Catch failures, which runs them all and leaves by Failed when any failed, with Errors.",
		Example:  "Parallel Score lead over the new leads, at most 4 at once, then sort by their scores",
		Examples: cognition.ConfigExample(Parallel, `{"graph":"fn-score","limit":4}`),
		Tags:     []string{"parallel", "map", "fan out"},
		Effects:  true,
		Config: json.RawMessage(`{"type":"object","properties":{"graph":{"type":"string","title":"Graph","description":"The id of the graph to run per item; its inputs item and index get the item and its index"},
			"limit":{"type":"integer","title":"Limit","description":"How many runs at once (8 when unset)","min":1,"max":32},
			"catch":{"type":"boolean","title":"Catch failures","description":"Run every item and leave by Failed when any failed, instead of failing this run"},
			"inputs":{"type":"array","title":"Inputs","readOnly":true},"outputs":{"type":"array","title":"Outputs","readOnly":true}}}`),
		PinsFor: func(config json.RawMessage) (cognition.Pins, error) {
			c, err := signaturePins(config)
			if err != nil {
				return cognition.Pins{}, err
			}
			in := []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("items", "Items", cognition.Any, "The items, a JSON array: one run each")}
			for _, p := range c.Inputs {
				if p.ID != itemPin && p.ID != indexPin {
					in = append(in, p)
				}
			}
			out := []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("results", "Results", "json", "Each run's outputs, in the items' order (null for a failed one)")}
			if c.Catch {
				out = append(out, cognition.ExecPin("failed", "Failed"),
					cognition.DataPin("errors", "Errors", "json", "Each run's error in order, \"\" for one that succeeded"))
			}
			return cognition.Pins{In: in, Out: out}, nil
		},
		Normalize: normalizeSignature,
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c parallelConfig
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			if c.Graph == "" {
				return nil, "", fmt.Errorf("Parallel names no graph")
			}
			items, err := cognition.Get[[]any](in, "items")
			if err != nil {
				return nil, "", err
			}
			if len(items) > x.MaxIterations {
				return nil, "", fmt.Errorf("the list has %d items, more than the %d iterations a loop may run", len(items), x.MaxIterations)
			}
			shared := cognition.Values{}
			for k, v := range in {
				if k != "items" {
					shared[k] = v
				}
			}
			return parallel(x, c, items, shared)
		},
	})
}

// await waits for list (all of it, or the first to end when any), at most
// timeout seconds, then cancels what is still running.
func await(x *cognition.Exec, list []*cognition.Pending, anyOne bool, timeout float64) (cognition.Values, string, error) {
	defer func() {
		for _, p := range list {
			p.Cancel()
		}
	}()
	var expired <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(time.Duration(timeout * float64(time.Second)))
		defer t.Stop()
		expired = t.C
	}
	first := -1
	ended := make(chan int, len(list))
	for i, p := range list {
		go func() {
			select {
			case <-p.Done():
				ended <- i
			case <-x.Context().Done():
			}
		}()
	}
	exit := cognition.Then
	for left := len(list); left > 0; left-- {
		select {
		case i := <-ended:
			if first < 0 {
				first = i
			}
		case <-expired:
			exit = "timedOut"
		case <-x.Context().Done():
			return nil, "", fmt.Errorf("the run ended while awaiting %d branches: %w", len(list), x.Context().Err())
		}
		if exit != cognition.Then || anyOne {
			break
		}
	}
	results, outputs, failed := make([]any, len(list)), make([]any, len(list)), 0
	for i, p := range list {
		out, err, done := p.Result()
		r := map[string]any{"done": done, "outputs": nil, "error": ""}
		switch {
		case !done:
			r["error"] = "still running: cancelled"
		case err != nil:
			r["error"] = err.Error()
			failed++
		default:
			r["outputs"], outputs[i] = map[string]any(out), map[string]any(out)
		}
		results[i] = r
	}
	return cognition.Values{"results": results, "outputs": outputs, "first": first, "failed": failed}, exit, nil
}

// parallel runs c's graph once per item, at most c.Limit at once.
func parallel(x *cognition.Exec, c parallelConfig, items []any, shared cognition.Values) (cognition.Values, string, error) {
	limit := c.Limit
	if limit <= 0 {
		limit = 8
	}
	limit = min(limit, 32)
	results, errs := make([]any, len(items)), make([]any, len(items))
	var mu sync.Mutex
	var firstErr error
	var running []*cognition.Pending
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, item := range items {
		select {
		case slots <- struct{}{}:
		case <-x.Context().Done():
		}
		if x.Context().Err() != nil {
			break
		}
		mu.Lock()
		stop := firstErr != nil && !c.Catch
		mu.Unlock()
		if stop {
			<-slots
			break
		}
		inputs := cognition.Values{itemPin: item, indexPin: i}
		for k, v := range shared {
			inputs[k] = v
		}
		p := startGraph(x, c.Graph, inputs)
		mu.Lock()
		running = append(running, p)
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			<-p.Done()
			out, err, _ := p.Result()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[i] = err.Error()
				if firstErr == nil {
					firstErr = fmt.Errorf("item %d: %w", i, err)
					if !c.Catch {
						for _, q := range running {
							q.Cancel()
						}
					}
				}
				return
			}
			results[i], errs[i] = map[string]any(out), ""
		}()
	}
	wg.Wait()
	if err := x.Context().Err(); err != nil {
		return nil, "", fmt.Errorf("the run ended during Parallel: %w", err)
	}
	if firstErr != nil && !c.Catch {
		return nil, "", fmt.Errorf("Parallel's run of %s failed for %w", c.Graph, firstErr)
	}
	for i := range errs {
		if errs[i] == nil {
			errs[i] = ""
		}
	}
	if c.Catch {
		if firstErr != nil {
			return cognition.Values{"results": results, "errors": errs}, "failed", nil
		}
		return cognition.Values{"results": results, "errors": errs}, cognition.Then, nil
	}
	return cognition.Values{"results": results}, cognition.Then, nil
}
