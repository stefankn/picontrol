package web

import (
	"bytes"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
)

// The spec, parsed once for all tests.
var specModel = sync.OnceValues(func() (validator.Validator, error) {
	doc, err := libopenapi.NewDocument(spec)
	if err != nil {
		return nil, err
	}
	v, errs := validator.NewValidator(doc)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return v, nil
})

func specValidator(t *testing.T) validator.Validator {
	t.Helper()
	v, err := specModel()
	if err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	return v
}

// specRoutes returns the spec's operations as ServeMux patterns, such as
// "POST /api/system/{action}".
func specRoutes(t *testing.T) []string {
	t.Helper()
	doc, err := libopenapi.NewDocument(spec)
	if err != nil {
		t.Fatal(err)
	}
	model, err := doc.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for path, item := range model.Model.Paths.PathItems.FromOldest() {
		for method := range item.GetOperations().FromOldest() {
			routes = append(routes, strings.ToUpper(method)+" "+path)
		}
	}
	slices.Sort(routes)
	return routes
}

func TestSpecIsValid(t *testing.T) {
	if ok, errs := specValidator(t).ValidateDocument(); !ok {
		for _, e := range errs {
			t.Errorf("%s: %s (line %d)", e.Message, e.Reason, e.SpecLine)
			for _, f := range e.SchemaValidationErrors {
				t.Errorf("  %s at %s", f.Reason, f.FieldPath+f.KeywordLocation)
			}
		}
	}
}

func TestSpecRoutes(t *testing.T) {
	var code []string
	for _, rt := range (&Server{}).apiRoutes() {
		code = append(code, rt.pattern)
	}
	slices.Sort(code)
	if got := specRoutes(t); !slices.Equal(got, code) {
		t.Errorf("openapi.yaml has the routes\n  %s\nserver.go has\n  %s", strings.Join(got, "\n  "), strings.Join(code, "\n  "))
	}
}

func TestSpecServed(t *testing.T) {
	if !bytes.Contains(spec, []byte(specVersion)) {
		t.Fatalf("openapi.yaml lacks the line %q that the version replaces", specVersion)
	}
	r := newRig(t)
	code, body := r.do("GET", "/api/openapi.yaml", "")
	if code != 200 || !strings.Contains(body, "\n  version: \"test\"\n") || !strings.HasPrefix(body, "# picontrol's HTTP API") {
		t.Errorf("GET /api/openapi.yaml: %d %.200s", code, body)
	}
}

// inSpec reports whether the spec describes method and path.
func inSpec(t *testing.T, method, path string) bool {
	for _, rt := range specRoutes(t) {
		m, tmpl, _ := strings.Cut(rt, " ")
		re := "^" + regexp.MustCompile(`\\\{[^/]+\\\}`).ReplaceAllString(regexp.QuoteMeta(tmpl), `[^/]+`) + "$"
		if m == method && regexp.MustCompile(re).MatchString(path) {
			return true
		}
	}
	return false
}

// checkResponse validates an answer from the API against the spec, if the
// spec describes its route. body is the answer's body, already read.
func checkResponse(t *testing.T, req *http.Request, resp *http.Response, body []byte) {
	t.Helper()
	if !inSpec(t, req.Method, req.URL.Path) {
		return
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if ok, errs := specValidator(t).ValidateHttpResponse(req, resp); !ok {
		for _, e := range errs {
			t.Errorf("%s %s answered %d, which doesn't match openapi.yaml: %s: %s", req.Method, req.URL.Path, resp.StatusCode, e.Message, e.Reason)
			for _, f := range e.SchemaValidationErrors {
				t.Errorf("  %s at %s", f.Reason, f.FieldPath+f.KeywordLocation)
			}
		}
	}
}
