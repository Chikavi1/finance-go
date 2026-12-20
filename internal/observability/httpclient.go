package observability

import (
	"context"
	"errors"
	"io"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type originalRequestKey struct{}

type safeTransport struct {
	instrumented http.RoundTripper
}

type originalTransport struct {
	base http.RoundTripper
}

type transportError struct {
	err error
}

type safeBody struct{ io.ReadCloser }
type restoredBody struct{ io.ReadCloser }

func (e *transportError) Error() string { return "outbound HTTP transport failed" }
func (e *transportError) Unwrap() error { return e.err }

func (b safeBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		return n, &transportError{err: err}
	}
	return n, err
}

func (b safeBody) Close() error {
	if err := b.ReadCloser.Close(); err != nil {
		return &transportError{err: err}
	}
	return nil
}

func (b restoredBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	return n, originalError(err)
}

func (b restoredBody) Close() error { return originalError(b.ReadCloser.Close()) }

func originalError(err error) error {
	var wrapped *transportError
	if errors.As(err, &wrapped) {
		return wrapped.err
	}
	return err
}

// HTTPTransport keeps object paths, query strings and transport errors out of telemetry.
func HTTPTransport(base http.RoundTripper) http.RoundTripper {
	return &safeTransport{instrumented: otelhttp.NewTransport(&originalTransport{base: base},
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return "HTTP " + r.Method
		}))}
}

func (t *safeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := context.WithValue(req.Context(), originalRequestKey{}, req)
	sanitized := req.Clone(ctx)
	if sanitized.Header == nil {
		sanitized.Header = make(http.Header)
	}
	sanitized.URL.Path = "/"
	sanitized.URL.RawPath = ""
	sanitized.URL.RawQuery = ""
	sanitized.URL.ForceQuery = false
	sanitized.URL.User = nil
	sanitized.URL.Opaque = ""
	sanitized.URL.Fragment = ""
	sanitized.URL.RawFragment = ""
	resp, err := t.instrumented.RoundTrip(sanitized)
	if resp != nil && resp.Body != nil {
		resp.Body = restoredBody{resp.Body}
	}
	return resp, originalError(err)
}

func (t *originalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	original, ok := req.Context().Value(originalRequestKey{}).(*http.Request)
	if !ok {
		return nil, errors.New("original outbound request missing")
	}
	restored := original.Clone(req.Context())
	restored.Header = req.Header.Clone()
	restored.Body = req.Body
	resp, err := t.base.RoundTrip(restored)
	if err != nil {
		return resp, &transportError{err: err}
	}
	if resp != nil && resp.Body != nil {
		resp.Body = safeBody{resp.Body}
	}
	return resp, nil
}
