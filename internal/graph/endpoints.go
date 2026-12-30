package graph

//go:generate go test -run ^TestREADMESync$ -update-readme

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Endpoint is one Microsoft Graph request used in a renewal round.
type Endpoint struct {
	// ID identifies the endpoint in results and statistics, which never
	// carry the path. Keep it stable when the catalog changes.
	ID int `json:"id"`
	// Path is relative to the version root. For application tokens the
	// "/me/" prefix is rewritten to "/users/<username>/".
	Path   string `json:"path"`
	Method string `json:"method"`
	// Beta marks paths that exist only on the beta endpoint.
	Beta bool `json:"beta,omitempty"`
	// AppOnly marks paths that also work with an application
	// (client-credentials) token.
	AppOnly bool `json:"app_only,omitempty"`
	// Permission is the Microsoft Graph permission required by this endpoint.
	Permission string `json:"permission"`
}

// Version returns the Graph API version segment ("v1.0" or "beta").
func (e Endpoint) Version() string {
	if e.Beta {
		return "beta"
	}
	return "v1.0"
}

// CatalogSource tells which catalog this build uses.
const CatalogSource = catalogSource

// Endpoints is the endpoint catalog compiled into this build.
var Endpoints = mustLoadCatalog()

func mustLoadCatalog() []Endpoint {
	raw, err := catalogJSON()
	if err != nil {
		panic(fmt.Sprintf("endpoint catalog (%s): %v", catalogSource, err))
	}
	eps, err := ParseCatalog(raw)
	if err != nil {
		panic(fmt.Sprintf("endpoint catalog (%s): %v", catalogSource, err))
	}
	return eps
}

// ParseCatalog decodes and checks a JSON endpoint catalog. Errors name
// entries by position and ID, never by path.
func ParseCatalog(raw []byte) ([]Endpoint, error) {
	var eps []Endpoint
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&eps); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if len(eps) == 0 {
		return nil, errors.New("no endpoints")
	}
	ids := make(map[int]bool, len(eps))
	appOnly := false
	for i, e := range eps {
		switch {
		case e.ID <= 0 || ids[e.ID]:
			return nil, fmt.Errorf("entry %d: id %d must be positive and unique", i+1, e.ID)
		case !strings.HasPrefix(e.Path, "/"):
			return nil, fmt.Errorf("entry %d (id %d): path must start with /", i+1, e.ID)
		case e.Method != http.MethodGet && e.Method != http.MethodPut:
			return nil, fmt.Errorf("entry %d (id %d): method must be GET or PUT", i+1, e.ID)
		case e.Permission == "":
			return nil, fmt.Errorf("entry %d (id %d): permission is required", i+1, e.ID)
		}
		ids[e.ID] = true
		appOnly = appOnly || e.AppOnly
	}
	if !appOnly {
		return nil, errors.New("no app_only endpoint, so app-only accounts would send nothing")
	}
	return eps, nil
}

// Available returns a copy of the endpoints usable with the given token kind.
func Available(appOnly bool) []Endpoint {
	if !appOnly {
		return slices.Clone(Endpoints)
	}
	var out []Endpoint
	for _, e := range Endpoints {
		if e.AppOnly {
			out = append(out, e)
		}
	}
	return out
}

// Permissions returns the sorted unique Microsoft Graph permission names
// required for the endpoints returned by Available(appOnly).
func Permissions(appOnly bool) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, e := range Available(appOnly) {
		if _, ok := seen[e.Permission]; !ok {
			seen[e.Permission] = struct{}{}
			out = append(out, e.Permission)
		}
	}
	slices.Sort(out)
	return out
}
