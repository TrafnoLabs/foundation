package twilio

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/voice"
)

// TokenLife is how long a browser's token works: long enough to join a call.
const TokenLife = time.Hour

// token is a Twilio access token (a JWT signed with the API key's secret)
// that lets one browser take calls under its name. It has no outgoing
// grant, so a browser alone can never call anybody.
func (x *Session) token(client string) (json.RawMessage, error) {
	if !voice.ValidClient(client) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "client is letters, digits, _ and -")
	}
	if err := x.ready(); err != nil {
		return nil, err
	}
	now := x.o.now()
	until := now.Add(TokenLife)
	part := func(v any) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	body := part(map[string]any{"typ": "JWT", "alg": "HS256", "cty": "twilio-fpa;v=1"}) + "." + part(map[string]any{
		"jti": x.kept.Key + "-" + strconv.FormatUint(features.NewTSID(), 10), "iss": x.kept.Key, "sub": x.st.AccountSID,
		"iat": now.Unix(), "nbf": now.Add(-30 * time.Second).Unix(), "exp": until.Unix(),
		"grants": map[string]any{"identity": client, "voice": map[string]any{"incoming": map[string]any{"allow": true}}},
	})
	m := hmac.New(sha256.New, []byte(x.kept.Secret))
	m.Write([]byte(body))
	return json.Marshal(map[string]any{
		"provider": TypeID, "client": client, "expiresAt": until.Format(time.RFC3339),
		"token": body + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)),
	})
}
