package asyncq

import (
	"bytes"
	"testing"

	"github.com/curtisnewbie/miso/flow"
	"github.com/curtisnewbie/miso/util/json"
)

func TestEnvelopeRoundTrip(t *testing.T) {
	rail := flow.EmptyRail().
		WithCtxVal(flow.XTraceId, "trace-1").
		WithCtxVal(flow.XSpanId, "span-1").
		WithCtxVal(flow.XUsername, "alice")
	payload := []byte(`{"id":42,"name":"widget"}`)
	original := append([]byte(nil), payload...)

	env, err := buildEnvelope(rail, payload)
	if err != nil {
		t.Fatalf("buildEnvelope returned error: %v", err)
	}
	if !bytes.Equal(payload, original) {
		t.Fatalf("buildEnvelope mutated the caller's payload: got %q want %q", payload, original)
	}

	// The body is the envelope itself: a JSON object with exactly trace and payload.
	var body map[string]any
	if err := json.ParseJson(env, &body); err != nil {
		t.Fatalf("envelope is not a JSON object: %q, %v", env, err)
	}
	if len(body) != 2 {
		t.Fatalf("envelope must carry exactly trace and payload, got %v", body)
	}
	if _, ok := body["trace"]; !ok {
		t.Fatalf("envelope is missing the trace key: %v", body)
	}
	if _, ok := body["payload"]; !ok {
		t.Fatalf("envelope is missing the payload key: %v", body)
	}

	trace, got, err := parseEnvelope(env)
	if err != nil {
		t.Fatalf("parseEnvelope returned error: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch: got %q want %q", got, payload)
	}
	want := map[string]string{
		flow.XTraceId:  "trace-1",
		flow.XSpanId:   "span-1",
		flow.XUsername: "alice",
	}
	for k, v := range want {
		if trace[k] != v {
			t.Fatalf("trace key %q: got %q want %q", k, trace[k], v)
		}
	}
}

func TestEnvelopeEmptyPayloadRoundTrip(t *testing.T) {
	env, err := buildEnvelope(flow.EmptyRail(), []byte{})
	if err != nil {
		t.Fatalf("buildEnvelope returned error: %v", err)
	}

	var body struct {
		Payload *string `json:"payload"`
	}
	if err := json.ParseJson(env, &body); err != nil {
		t.Fatalf("failed to parse envelope body: %v", err)
	}
	if body.Payload == nil || *body.Payload != "" {
		t.Fatalf("empty payload must be written as an empty string, got %v", body.Payload)
	}

	_, got, err := parseEnvelope(env)
	if err != nil {
		t.Fatalf("parseEnvelope returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("empty payload mismatch: got %q want empty", got)
	}
}

func TestEnvelopeKeepsTraceWhenPayloadFailsToDecode(t *testing.T) {
	trace, payload, err := parseEnvelope([]byte(`{"trace":{"X-B3-TraceId":"t-1"},"payload":"%%%not-base64"}`))
	if err == nil {
		t.Fatal("expected an invalid base64 payload to fail")
	}
	if payload != nil {
		t.Fatalf("no payload must be returned on error, got %q", payload)
	}
	if trace[flow.XTraceId] != "t-1" {
		t.Fatalf("trace must survive the decode error, got %v", trace)
	}
}

func TestEnvelopeRejectsNonEnvelopePayloads(t *testing.T) {
	cases := [][]byte{
		[]byte(`{"a":1}`),
		{0x00, 0x01, 0xff},
		{},
		[]byte(`{}`),
		[]byte(`null`),
		[]byte(`[]`),
		[]byte(`{"payload":null}`),
		[]byte(`{"trace":{},"payload":"%%%not-base64"}`),
		[]byte("plain task payload"),
		[]byte(`{"payload":""}x`),
		[]byte("\xef\xbb\xbf" + `{"payload":""}`),
	}
	for _, body := range cases {
		trace, got, err := parseEnvelope(body)
		if err == nil {
			t.Fatalf("expected error for non-envelope payload %q", body)
		}
		if got != nil {
			t.Fatalf("non-envelope payload must not be returned as payload, got %q", got)
		}
		if len(trace) != 0 {
			t.Fatalf("non-envelope payload must not return trace values, got %v", trace)
		}
	}
}

func TestEnvelopeOmitsEmptyTraceValues(t *testing.T) {
	rail := flow.EmptyRail().
		WithCtxVal(flow.XTraceId, "trace-1").
		WithCtxVal(flow.XSpanId, "span-1")

	env, err := buildEnvelope(rail, []byte("payload"))
	if err != nil {
		t.Fatalf("buildEnvelope returned error: %v", err)
	}
	var body struct {
		Trace map[string]string `json:"trace"`
	}
	if err := json.ParseJson(env, &body); err != nil {
		t.Fatalf("failed to parse envelope body: %v", err)
	}
	if len(body.Trace) == 0 {
		t.Fatal("expected non-empty trace values to be written")
	}
	for _, k := range flow.GetPropagationKeys() {
		if rail.CtxValStr(k) != "" {
			continue
		}
		if _, ok := body.Trace[k]; ok {
			t.Fatalf("empty trace key %q must be omitted", k)
		}
	}
}

func TestEnqueueWhenNotBootstrappedReturnsError(t *testing.T) {
	if module().getClient() != nil {
		t.Fatal("expected no client before bootstrap")
	}
	_, err := Enqueue(flow.EmptyRail(), "test:task", []byte("payload"))
	if err == nil {
		t.Fatal("expected an error when asyncq is not bootstrapped")
	}
}
