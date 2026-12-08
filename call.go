package veeamspc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
)

// Result is the version-independent outcome of Call.
type Result struct {
	Status int
	Header http.Header
	Body   []byte // raw response body
	Data   any    // Body decoded as JSON (nil if empty or not JSON)
}

// Decode unmarshals the response body into v.
func (r *Result) Decode(v any) error { return json.Unmarshal(r.Body, v) }

// Call invokes an API operation by its operationId on the typed client of the
// client's current version, without importing that version's package in your
// code. This is the equivalent of the Python SDK's vc.call(vc.api(...).op):
// the version chosen with WithAPIVersion, SetVersion or Detect decides which
// generated package serves the call, and X-Client-Version is set for you.
//
//	res, err := c.Call(ctx, "GetCompanies", veeamspc.Params{"limit": 100})
//	res, err := c.Call(ctx, "GetCompany", uid, nil)
//
// args are the operation's arguments after ctx, in order: path parameters
// (strings), then the query-parameter set (Params, a map, or nil), then a JSON
// request body (any value or map) where the operation has one. Arguments are
// converted to the version's types through JSON, so a field missing in an older
// version is rejected with an error rather than silently ignored. A non-2xx
// status is returned as *Error. The version package must be linked in
// (import vspc/all or the specific vspc/vX_Y package).
func (c *Client) Call(ctx context.Context, operation string, args ...any) (*Result, error) {
	return c.callFor(ctx, c.Version(), operation, args)
}

// Params is a set of query parameters for Call, keyed by the API names
// ("limit", "offset", "filter", "sort", "expand", ...).
type Params map[string]any

func (c *Client) callFor(ctx context.Context, version, op string, args []any) (*Result, error) {
	t, err := c.typedFor(version)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(op, "WithResponse")
	m := reflect.ValueOf(t).MethodByName(name + "WithResponse")
	if !m.IsValid() {
		m = reflect.ValueOf(t).MethodByName(name + "WithBodyWithResponse")
		if !m.IsValid() {
			return nil, fmt.Errorf("veeamspc: API %s has no operation %q", version, op)
		}
	}
	mt := m.Type()
	// parameters after ctx, without the trailing reqEditors variadic
	n := mt.NumIn()
	if mt.IsVariadic() {
		n--
	}
	want := n - 1
	if len(args) > want {
		return nil, fmt.Errorf("veeamspc: %s takes %d argument(s) after ctx, got %d", op, want, len(args))
	}
	in := make([]reflect.Value, 0, n)
	in = append(in, reflect.ValueOf(ctx))
	for i := 1; i < n; i++ {
		pt := mt.In(i)
		var a any
		if i-1 < len(args) {
			a = args[i-1]
		}
		v, err := convertArg(a, pt)
		if err != nil {
			return nil, fmt.Errorf("veeamspc: %s argument %d: %w", op, i, err)
		}
		in = append(in, v)
	}
	out := m.Call(in)
	if e, _ := out[1].Interface().(error); e != nil {
		return nil, wrapTransport(e)
	}
	return resultOf(out[0])
}

func convertArg(a any, pt reflect.Type) (reflect.Value, error) {
	if a == nil {
		return reflect.Zero(pt), nil
	}
	av := reflect.ValueOf(a)
	if av.Type().AssignableTo(pt) {
		return av, nil
	}
	if pt.Kind() == reflect.String && av.Kind() == reflect.String {
		return av.Convert(pt), nil
	}
	if pt == reflect.TypeOf((*io.Reader)(nil)).Elem() {
		b, err := json.Marshal(a)
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(strings.NewReader(string(b))), nil
	}
	b, err := json.Marshal(a)
	if err != nil {
		return reflect.Value{}, err
	}
	nv := reflect.New(pt)
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if pt.Kind() == reflect.Pointer && pt.Elem().Kind() == reflect.Struct {
		dec.DisallowUnknownFields() // a query parameter this version lacks
	}
	if err := dec.Decode(nv.Interface()); err != nil {
		return reflect.Value{}, err
	}
	return nv.Elem(), nil
}

func resultOf(rv reflect.Value) (*Result, error) {
	if rv.IsNil() {
		return nil, errors.New("veeamspc: empty response")
	}
	s := rv.Elem()
	hr, _ := s.FieldByName("HTTPResponse").Interface().(*http.Response)
	body, _ := s.FieldByName("Body").Interface().([]byte)
	if hr == nil {
		return nil, errors.New("veeamspc: response has no HTTP status")
	}
	if hr.StatusCode < 200 || hr.StatusCode > 299 {
		if len(body) > maxErrorBody {
			body = body[:maxErrorBody]
		}
		return nil, newError(hr, body)
	}
	res := &Result{Status: hr.StatusCode, Header: hr.Header, Body: body}
	if len(body) > 0 {
		var d any
		if json.Unmarshal(body, &d) == nil {
			res.Data = d
		}
	}
	return res, nil
}
