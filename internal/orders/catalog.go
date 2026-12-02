package orders

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/stuttgart-things/claims/internal/templates"
)

// CatalogField is the field machinery-order-service adds to every template
// of its catalog: the management clusters it can be ordered on.
const CatalogField = "managementClusters"

// CatalogCluster is a management cluster a catalog template can be ordered
// on, as the order service lists it.
type CatalogCluster struct {
	Name         string `json:"name"`
	Lab          string `json:"lab,omitempty"`
	Ready        bool   `json:"ready"`
	ReadyMessage string `json:"readyMessage,omitempty"`
}

// CatalogTemplate is a template of the order service's catalog: the
// caller's effective schema from claim-machinery-api (the role profile
// applied), the clusters that take it, and the object as the service sent
// it (for -o json).
type CatalogTemplate struct {
	Template templates.ClaimTemplate
	Clusters []CatalogCluster
	Raw      json.RawMessage
}

func decodeCatalogTemplate(raw []byte) (*CatalogTemplate, error) {
	var t templates.ClaimTemplate
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("order service: decoding a template: %w", err)
	}
	var extra struct {
		Clusters []CatalogCluster `json:"managementClusters"`
	}
	if err := json.Unmarshal(raw, &extra); err != nil {
		return nil, fmt.Errorf("order service: decoding a template's %s: %w", CatalogField, err)
	}
	return &CatalogTemplate{Template: t, Clusters: extra.Clusters, Raw: json.RawMessage(raw)}, nil
}

// Templates is the catalog for the caller (GET /api/v1/templates): only
// what the caller may order and some management cluster takes.
func (c *Client) Templates() ([]*CatalogTemplate, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/templates", nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("order service: decoding the template list: %w", err)
	}
	out := make([]*CatalogTemplate, 0, len(list.Items))
	for _, item := range list.Items {
		t, err := decodeCatalogTemplate(item)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// Template is one catalog template for the caller
// (GET /api/v1/templates/{name}). 404: no such template, the caller may not
// order it, or no management cluster takes it.
func (c *Client) Template(name string) (*CatalogTemplate, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/templates/"+url.PathEscape(name), nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return decodeCatalogTemplate(raw)
}

// ClusterNames are the names of the clusters, in the service's order.
func (t *CatalogTemplate) ClusterNames() []string {
	out := make([]string, 0, len(t.Clusters))
	for _, c := range t.Clusters {
		out = append(out, c.Name)
	}
	return out
}
