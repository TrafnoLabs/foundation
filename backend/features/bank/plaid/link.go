package plaid

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
)

// visit is one time the page was opened.
type visit struct {
	Finished string `json:"finished_at"`
	Results  struct {
		Items []struct {
			PublicToken string `json:"public_token"`
			Institution struct {
				Name string `json:"name"`
			} `json:"institution"`
		} `json:"item_add_results"`
	} `json:"results"`
}

// linker signs a person in to their bank on Plaid's hosted page.
type linker struct{ o Options }

// session is what a finish needs: the page's token, and whether it renews
// the sign-in there is.
type session struct {
	Page  string `json:"page"`
	Renew bool   `json:"renew,omitempty"`
}

func (l linker) Start(ctx adapter.Context, conn adapter.Connection, back, person string) (string, json.RawMessage, error) {
	x, err := open(conn, l.o)
	if err != nil {
		return "", nil, err
	}
	var got struct {
		Token string `json:"link_token"`
		URL   string `json:"hosted_link_url"`
	}
	body := func() map[string]any {
		return map[string]any{
			"client_name": "Axiom", "language": "en", "country_codes": []string{"US"},
			"user":        map[string]any{"client_user_id": person},
			"hosted_link": map[string]any{"completion_redirect_uri": back},
		}
	}
	renew := x.st.AccessToken != ""
	if renew {
		b := body()
		b["access_token"] = x.st.AccessToken
		err = x.post(ctx, "/link/token/create", b, &got)
		var r *refusal
		if errors.As(err, &r) && slices.Contains(gone, r.Code) {
			renew = false
		}
	}
	if !renew {
		b := body()
		b["products"] = []string{"transactions"}
		b["transactions"] = map[string]any{"days_requested": History}
		err = x.post(ctx, "/link/token/create", b, &got)
	}
	if err != nil {
		return "", nil, told(err)
	}
	if got.URL == "" || got.Token == "" {
		return "", nil, connectors.Errorf(connectors.CodeUnavailable, "Plaid gave no page to sign in on")
	}
	raw, _ := json.Marshal(session{Page: got.Token, Renew: renew})
	return got.URL, raw, nil
}

func (l linker) Finish(ctx adapter.Context, conn adapter.Connection, raw json.RawMessage) (string, string, error) {
	x, err := open(conn, l.o)
	if err != nil {
		return "", "", err
	}
	var s session
	if json.Unmarshal(raw, &s) != nil || s.Page == "" {
		return "", "", connectors.Errorf(connectors.CodeInvalid, "this sign-in cannot be read: start it again").NotRetryable()
	}
	unfinished := connectors.Errorf(connectors.CodeNotFound, "the sign-in was not finished").NotRetryable()
	var got struct {
		Sessions []visit `json:"link_sessions"`
	}
	if err := x.post(ctx, "/link/token/get", map[string]any{"link_token": s.Page}, &got); err != nil {
		return "", "", told(err)
	}
	if s.Renew { // nothing new is given: the sign-in there is works again
		if !slices.ContainsFunc(got.Sessions, func(v visit) bool {
			return v.Finished != ""
		}) {
			return "", "", unfinished
		}
		if err := x.item(ctx); err != nil {
			var r *refusal
			if errors.As(err, &r) && slices.Contains(again, r.Code) {
				return "", "", unfinished
			}
			return "", "", told(err)
		}
		as, err := x.accounts(ctx)
		if err != nil {
			return "", "", told(err)
		}
		return x.st.AccessToken, as.Bank, nil
	}
	for _, v := range slices.Backward(got.Sessions) {
		for _, i := range v.Results.Items {
			if i.PublicToken == "" {
				continue
			}
			var token struct {
				Access string `json:"access_token"`
			}
			if err := x.post(ctx, "/item/public_token/exchange", map[string]any{"public_token": i.PublicToken}, &token); err != nil {
				return "", "", told(err)
			}
			return token.Access, first(i.Institution.Name, "Your bank"), nil
		}
	}
	return "", "", unfinished
}

// Unlink removes the sign-in at Plaid, whose token then opens nothing.
func (l linker) Unlink(ctx adapter.Context, conn adapter.Connection) error {
	x, err := open(conn, l.o)
	if err != nil || x.st.AccessToken == "" {
		return err
	}
	err = x.post(ctx, "/item/remove", map[string]any{"access_token": x.st.AccessToken}, nil)
	var r *refusal
	if errors.As(err, &r) && slices.Contains(gone, r.Code) {
		return nil
	}
	return told(err)
}
