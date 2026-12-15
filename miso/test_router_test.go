package miso_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/curtisnewbie/miso/miso"
	"github.com/gin-gonic/gin"
)

// Seam: public route registration API (miso.HttpGet/HttpPost/HttpAny, AutoHandler) + miso.TestRouter + httptest.

type testRouterHelloReq struct {
	Name string `json:"name"`
}

type testRouterHelloRes struct {
	Greeting string `json:"greeting"`
}

func TestTestRouterServesRegisteredRoutes(t *testing.T) {
	miso.HttpPost("/test-router/hello", miso.AutoHandler[testRouterHelloReq, testRouterHelloRes](
		func(inb *miso.Inbound, req testRouterHelloReq) (testRouterHelloRes, error) {
			return testRouterHelloRes{Greeting: "hello " + req.Name + " " + inb.Rail().TraceId()}, nil
		}))
	miso.HttpGet("/test-router/raw", miso.RawHandler(func(inb *miso.Inbound) {
		inb.WriteString("raw")
	}))
	miso.HttpAny("/test-router/any", func(inb *miso.Inbound) {
		inb.WriteString("any")
	})

	engine := miso.TestRouter()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/test-router/hello", strings.NewReader(`{"name":"world"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(miso.XTraceId, "trace-123")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /test-router/hello status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var helloResp miso.GnResp[testRouterHelloRes]
	if err := json.Unmarshal(rec.Body.Bytes(), &helloResp); err != nil {
		t.Fatalf("decode hello response: %v, body = %s", err, rec.Body.String())
	}
	if helloResp.Error || helloResp.Data.Greeting != "hello world trace-123" {
		t.Fatalf("unexpected hello response: %+v", helloResp)
	}

	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test-router/raw", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "raw" {
		t.Fatalf("GET /test-router/raw status = %d, body = %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/test-router/any", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "any" {
		t.Fatalf("DELETE /test-router/any status = %d, body = %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test-router/unregistered", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /test-router/unregistered status = %d, want 404", rec.Code)
	}
}

func TestTestRouterRepeatedCallsKeepRegistry(t *testing.T) {
	miso.HttpGet("/test-router/repeat", miso.ResHandler[string](func(inb *miso.Inbound) (string, error) {
		return "repeat", nil
	}))
	miso.HttpAny("/test-router/repeat-any", func(inb *miso.Inbound) {
		inb.WriteString("repeat-any")
	})

	routesBefore := append([]miso.HttpRoute(nil), miso.GetHttpRoutes()...)

	first := miso.TestRouter()
	second := miso.TestRouter()

	for i, engine := range []*gin.Engine{first, second} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test-router/repeat", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"repeat"`) {
			t.Fatalf("engine %d GET /test-router/repeat status = %d, body = %s", i, rec.Code, rec.Body.String())
		}

		rec = httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/test-router/repeat-any", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "repeat-any" {
			t.Fatalf("engine %d POST /test-router/repeat-any status = %d, body = %q", i, rec.Code, rec.Body.String())
		}
	}

	if routesAfter := miso.GetHttpRoutes(); !reflect.DeepEqual(routesBefore, routesAfter) {
		t.Fatalf("GetHttpRoutes() changed across TestRouter calls: before=%+v after=%+v", routesBefore, routesAfter)
	}
}
