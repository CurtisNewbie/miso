package asyncq

import (
	"encoding/base64"

	"github.com/curtisnewbie/miso/errs"
	"github.com/curtisnewbie/miso/flow"
	"github.com/curtisnewbie/miso/util/json"
)

// Wire format written by miso enqueue helpers:
//
//	{"trace":{...},"payload":"<base64 std>"}
//
// Every task payload must be this body. There is no raw passthrough.
type envelope struct {
	Trace   map[string]string `json:"trace"`
	Payload *string           `json:"payload"`
}

// buildEnvelope never mutates the caller's bytes.
func buildEnvelope(rail flow.Rail, payload []byte) ([]byte, error) {
	trace := map[string]string{}
	flow.UsePropagationKeys(func(k string) {
		if v := rail.CtxValStr(k); v != "" {
			trace[k] = v
		}
	})
	encoded := base64.StdEncoding.EncodeToString(payload)
	body, err := json.WriteJson(envelope{
		Trace:   trace,
		Payload: &encoded,
	})
	if err != nil {
		return nil, errs.Wrapf(err, "failed to marshal asyncq envelope")
	}
	return body, nil
}

// parseEnvelope unwraps a miso envelope. Any payload that is not a JSON body with a present
// payload key is an error; there is no raw fallback.
func parseEnvelope(payload []byte) (map[string]string, []byte, error) {
	var env envelope
	if err := json.ParseJson(payload, &env); err != nil {
		return nil, nil, errs.Wrapf(err, "invalid asyncq envelope")
	}
	if env.Payload == nil {
		return env.Trace, nil, errs.NewErrf("invalid asyncq envelope: missing payload")
	}
	unwrapped, err := base64.StdEncoding.DecodeString(*env.Payload)
	if err != nil {
		return env.Trace, nil, errs.Wrapf(err, "invalid asyncq envelope payload")
	}
	return env.Trace, unwrapped, nil
}
