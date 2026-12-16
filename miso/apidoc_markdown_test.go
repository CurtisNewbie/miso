package miso

import (
	"strings"
	"testing"
)

func TestGenRouteCurl_RawJsonStyle(t *testing.T) {
	d := HttpRouteDoc{
		Method: "POST",
		Url:    "/api/raw",
		JsonRequestDesc: TypeDesc{
			Fields: []FieldDesc{
				{JsonName: "name", TypeNameAlias: "string"},
			},
		},
	}
	got := GenRouteCurl(d, "8080")

	for _, want := range []string{
		"curl -X POST 'http://localhost:8080/api/raw'",
		"-H 'Content-Type: application/json'",
		"-d '{\"name\":\"\"}'",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in cURL, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "-F ") {
		t.Errorf("raw JSON-style endpoint must not emit -F, got:\n%s", got)
	}
}

func TestGenRouteCurl_RawMultipart(t *testing.T) {
	d := HttpRouteDoc{
		Method:         "POST",
		Url:            "/ticket/image",
		MultipartFiles: []ParamDoc{{Name: "file", Desc: "uploaded image"}},
	}
	got := GenRouteCurl(d, "7788")

	if !strings.Contains(got, "-F 'file=@<path>'") {
		t.Errorf("expected multipart -F line, got:\n%s", got)
	}
	if strings.Contains(got, "-d ") {
		t.Errorf("multipart endpoint must not emit JSON -d, got:\n%s", got)
	}
	if strings.Contains(got, "application/json") {
		t.Errorf("multipart endpoint must not emit JSON content type, got:\n%s", got)
	}
}

func TestGenRouteCurl_RawMultipartSuppressesJsonBody(t *testing.T) {
	d := HttpRouteDoc{
		Method:         "POST",
		Url:            "/upload",
		MultipartFiles: []ParamDoc{{Name: "file"}, {Name: "thumb"}},
		JsonRequestDesc: TypeDesc{
			Fields: []FieldDesc{
				{JsonName: "name", TypeNameAlias: "string"},
			},
		},
	}
	got := GenRouteCurl(d, "8080")

	for _, want := range []string{"-F 'file=@<path>'", "-F 'thumb=@<path>'"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in cURL, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "-d ") || strings.Contains(got, "application/json") {
		t.Errorf("multipart endpoint must suppress JSON body, got:\n%s", got)
	}
}

func TestGenRouteCurl_RawEmptyUnchanged(t *testing.T) {
	d := HttpRouteDoc{Method: "POST", Url: "/ticket/events"}
	got := GenRouteCurl(d, "7788")
	want := "curl -X POST 'http://localhost:7788/ticket/events'\n"
	if got != want {
		t.Errorf("raw empty cURL changed:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestGenMarkDownDoc_MultipartForm(t *testing.T) {
	got := GenMarkDownDoc([]HttpRouteDoc{{
		Method:         "POST",
		Url:            "/ticket/image",
		MultipartFiles: []ParamDoc{{Name: "file", Desc: "uploaded image"}},
	}}, nil, MarkdownOpt{})
	if !strings.Contains(got, "- Multipart Form:") || !strings.Contains(got, `- "file": uploaded image`) {
		t.Errorf("expected multipart form documentation, got:\n%s", got)
	}
}
