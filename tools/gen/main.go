// Command gen generates the per-version API packages from spec/versions.json.
//
//	go run ./tools/gen                      regenerate everything (go generate ./...)
//	go run ./tools/gen add -api 3.8 -server 9.4 -spec path/to/spec.json
//
// "add" registers a new API version: it imports the spec (OpenAPI 3, or a
// Swagger 2.0 download, which is converted with node and tools/fix_openapi.py),
// appends it to spec/versions.json and regenerates. Nothing else needs editing:
// the vspc/vX_Y package, its register.go, vspc/all and the root package's
// version table (versions_gen.go) are all generated from spec/versions.json.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

const (
	module      = "github.com/Cenvora/veeam-spc-go"
	versionFile = "spec/versions.json"
	placeholder = "https://vspc.example.test:1280/api/v3"
)

// Version is one entry of spec/versions.json: an API version, oldest first,
// and the first VSPC console release that serves it.
type Version struct {
	API    string `json:"api"`    // X-Client-Version, e.g. "3.6.2"
	Server string `json:"server"` // console release, e.g. "9.2"
}

func (v Version) Pkg() string { return "v" + strings.ReplaceAll(v.API, ".", "_") }
func (v Version) Spec() string {
	return "spec/vspc_rest_" + strings.TrimPrefix(v.Pkg(), "v") + ".oas3.json"
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "add" {
		return add(args[1:])
	}
	vs, err := load()
	if err != nil {
		return err
	}
	return generate(vs)
}

func load() ([]Version, error) {
	b, err := os.ReadFile(versionFile)
	if err != nil {
		return nil, err
	}
	var vs []Version
	if err := json.Unmarshal(b, &vs); err != nil {
		return nil, fmt.Errorf("%s: %w", versionFile, err)
	}
	if len(vs) == 0 {
		return nil, fmt.Errorf("%s is empty", versionFile)
	}
	return vs, nil
}

var apiRe = regexp.MustCompile(`^\d+(\.\d+)+$`)

func add(args []string) error {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	api := fs.String("api", "", "API version, e.g. 3.8")
	server := fs.String("server", "", "first console release serving it, e.g. 9.4")
	spec := fs.String("spec", "", "spec file: OpenAPI 3 JSON or Swagger 2.0 JSON")
	_ = fs.Parse(args)
	if !apiRe.MatchString(*api) || !apiRe.MatchString(*server) || *spec == "" {
		return fmt.Errorf("usage: gen add -api 3.8 -server 9.4 -spec file.json")
	}
	vs, err := load()
	if err != nil {
		return err
	}
	nv := Version{API: *api, Server: *server}
	for _, v := range vs {
		if v.API == nv.API {
			return fmt.Errorf("API %s is already registered; replace %s to update it", nv.API, v.Spec())
		}
	}
	if err := importSpec(*spec, nv.Spec()); err != nil {
		return err
	}
	vs = append(vs, nv)
	if err := saveVersions(vs); err != nil {
		return err
	}
	return generate(vs)
}

// importSpec converts a Swagger 2.0 download if needed, points the server at a
// placeholder (downloads name a real portal) and writes the OAS3 file.
func importSpec(in, out string) error {
	b, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	var probe map[string]any
	if err := json.Unmarshal(b, &probe); err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	src := in
	if _, ok := probe["swagger"]; ok {
		tmp := out + ".tmp"
		defer os.Remove(tmp)
		if err := sh("npx", "-y", "swagger2openapi@7", "--patch", "--warnOnly", "--outfile", tmp, in); err != nil {
			return fmt.Errorf("swagger2openapi (needs node): %w", err)
		}
		if err := sh("python", "tools/fix_openapi.py", tmp, out); err != nil {
			return fmt.Errorf("fix_openapi.py (needs python): %w", err)
		}
		src = out
	}
	b, err = os.ReadFile(src)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	doc["servers"] = []any{map[string]any{"url": placeholder}}
	nb, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(nb, '\n'), 0o644)
}

func saveVersions(vs []Version) error {
	b, _ := json.MarshalIndent(vs, "", "  ")
	return os.WriteFile(versionFile, append(b, '\n'), 0o644)
}

func sh(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func generate(vs []Version) error {
	for _, v := range vs {
		if _, err := os.Stat(v.Spec()); err != nil {
			return fmt.Errorf("missing %s for API %s", v.Spec(), v.API)
		}
		cfg := fmt.Sprintf("package: %s\noutput: vspc/%s/client.gen.go\ngenerate:\n  models: true\n  client: true\noutput-options:\n  resolve-type-name-collisions: true\n", v.Pkg(), v.Pkg())
		if err := os.MkdirAll(filepath.Join("vspc", v.Pkg()), 0o755); err != nil {
			return err
		}
		tmp, err := os.CreateTemp("", "oapi-*.yaml")
		if err != nil {
			return err
		}
		_, _ = tmp.WriteString(cfg)
		tmp.Close()
		err = sh("go", "tool", "oapi-codegen", "-config", tmp.Name(), v.Spec())
		os.Remove(tmp.Name())
		if err != nil {
			return fmt.Errorf("oapi-codegen %s failed. For duplicate type names run: python tools/fix_dupes.py %s <TypeName>...: %w", v.API, v.Spec(), err)
		}
		if err := render("vspc/"+v.Pkg()+"/register.go", registerTmpl, v); err != nil {
			return err
		}
	}
	if err := render("vspc/all/all.go", allTmpl, vs); err != nil {
		return err
	}
	return render("versions_gen.go", versionsTmpl, vs)
}

func render(path string, t *template.Template, data any) error {
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return err
	}
	src, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, src, 0o644)
}

var funcs = template.FuncMap{"last": func(vs []Version) Version { return vs[len(vs)-1] }}

var registerTmpl = template.Must(template.New("r").Parse(`// Code generated by tools/gen; DO NOT EDIT.

package {{.Pkg}}

import veeamspc "` + module + `"

// APIVersion is the VSPC REST API version this package was generated for.
const APIVersion = "{{.API}}"

func init() {
	veeamspc.RegisterVersion(APIVersion, func(server string, d veeamspc.Doer, e veeamspc.EditorFunc) (any, error) {
		c, err := NewClientWithResponses(server, WithHTTPClient(d), WithRequestEditorFn(RequestEditorFn(e)))
		if err != nil {
			return nil, err
		}
		return c, nil
	})
}

// New returns the API {{.API}} client for c. It shares c's connections and
// credentials and declares X-Client-Version {{.API}} on every request.
func New(c *veeamspc.Client) (*ClientWithResponses, error) {
	return veeamspc.TypedFor[*ClientWithResponses](c, APIVersion)
}
`))

var allTmpl = template.Must(template.New("a").Parse(`// Code generated by tools/gen; DO NOT EDIT.

// Package all links in every generated API version so veeamspc.Typed can route
// to any of them. It is large; import single versions to keep builds small.
package all

import (
{{range .}}	_ "` + module + `/vspc/{{.Pkg}}"
{{end}})
`))

var versionsTmpl = template.Must(template.New("v").Funcs(funcs).Parse(`// Code generated by tools/gen from spec/versions.json; DO NOT EDIT.

package veeamspc

// SupportedVersions lists the REST API versions that have a generated
// sub-package, oldest first. The sub-package for a version is vspc/v<x_y_z>
// (3.6.1 -> vspc/v3_6_1).
var SupportedVersions = []string{ {{range $i, $v := .}}{{if $i}}, {{end}}"{{$v.API}}"{{end}} }

// LatestVersion is the default API version.
const LatestVersion = "{{(last .).API}}"

// serverToAPI maps the first console release that serves an API version.
var serverToAPI = []struct{ server, api string }{
{{range .}}	{"{{.Server}}", "{{.API}}"},
{{end}}}
`))
