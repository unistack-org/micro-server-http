package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	yamlcodec "go.unistack.org/micro-codec-yaml/v5"
	"go.unistack.org/micro/v5/errors"
	mmetadata "go.unistack.org/micro/v5/metadata"
	"go.unistack.org/micro/v5/server"
)

// dispatchHandler exposes unary, server-streaming, and client-streaming
// endpoints in the protoc-gen-go-micro v5 contract.
type dispatchHandler struct {
	Called bool
}

type PingReq struct {
	Name string `json:"name" protobuf:"1" yaml:"name"`
}

type PingRsp struct {
	Message string `json:"message" protobuf:"1" yaml:"message"`
}

func (h *dispatchHandler) Ping(ctx context.Context, req *PingReq) (*PingRsp, error) {
	h.Called = true
	return &PingRsp{Message: "pong:" + req.Name}, nil
}

func (h *dispatchHandler) PingErr(ctx context.Context, req *PingReq) (*PingRsp, error) {
	return nil, errors.New("TEST-ERR", "handler test error", 418)
}

func (h *dispatchHandler) PingStream(ctx context.Context, req *PingReq, stream server.Stream) error {
	return nil
}

func (h *dispatchHandler) PingClientStream(ctx context.Context, stream server.Stream) error {
	return nil
}

// dispatchServer boots an HTTP server with a v5-contract handler registered
// via the metadata-based NewHandler path.
func dispatchServer(t *testing.T, h *dispatchHandler) *Server {
	t.Helper()
	srv := NewServer(server.Codec("application/json", yamlcodec.NewCodec()))

	hdlr := srv.NewHandler(h, HandlerEndpoints([]EndpointMetadata{
		{Name: "Test.Ping", Path: "/v1/test/ping", Method: http.MethodPost},
		{Name: "Test.PingErr", Path: "/v1/test/pingerr", Method: http.MethodPost},
		{Name: "Test.PingStream", Path: "/v1/test/pingstream", Method: http.MethodPost},
		{Name: "Test.PingClientStream", Path: "/v1/test/pingclientstream", Method: http.MethodPost},
	}))
	if err := srv.Handle(hdlr); err != nil {
		t.Fatalf("handle: %v", err)
	}
	return srv
}

func postJSON(t *testing.T, srv *Server, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(mmetadata.HeaderContentType, "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	return w
}

// TestDispatchUnary is the end-to-end check for the v5 handler contract:
// the handler returns the reply (it is not passed in), and the dispatch must
// marshal that returned reply into the response body.
func TestDispatchUnary(t *testing.T) {
	h := &dispatchHandler{}
	srv := dispatchServer(t, h)

	w := postJSON(t, srv, "/v1/test/ping", `{"name":"uni"}`)

	if w.Code != http.StatusOK {
		t.Fatalf("unary: got status %d, want 200, body=%q", w.Code, w.Body.String())
	}
	if !h.Called {
		t.Fatalf("unary: handler was not called")
	}
	var got PingRsp
	if err := yamlcodec.NewCodec().Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unary: unmarshalling reply %q: %v", w.Body.String(), err)
	}
	if got.Message != "pong:uni" {
		t.Fatalf("unary: got reply %+v, want Message %q", got, "pong:uni")
	}
}

// TestDispatchErrorMapping verifies that a micro *errors.Error returned by the
// handler maps to its code in the HTTP status and its detail in the body.
func TestDispatchErrorMapping(t *testing.T) {
	h := &dispatchHandler{}
	srv := dispatchServer(t, h)

	w := postJSON(t, srv, "/v1/test/pingerr", `{"name":"uni"}`)

	if w.Code != http.StatusTeapot {
		t.Fatalf("error mapping: got status %d, want 418, body=%q", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "handler test error") {
		t.Fatalf("error mapping: body %q does not contain the error detail", w.Body.String())
	}
}

// TestDispatchStreamNotImplemented verifies that registered streaming
// endpoints are rejected with 501, since the HTTP transport is unary-only.
func TestDispatchStreamNotImplemented(t *testing.T) {
	h := &dispatchHandler{}
	srv := dispatchServer(t, h)

	for _, path := range []string{"/v1/test/pingstream", "/v1/test/pingclientstream"} {
		w := postJSON(t, srv, path, `{"name":"uni"}`)
		if w.Code != http.StatusNotImplemented {
			t.Fatalf("stream %s: got status %d, want 501", path, w.Code)
		}
		if !strings.Contains(w.Body.String(), "streaming is not supported") {
			t.Fatalf("stream %s: body %q does not mention the unsupported stream", path, w.Body.String())
		}
	}
}
