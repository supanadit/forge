package repository

import (
	"crypto/rand"
	"fmt"
	"sort"
	"time"

	"github.com/supanadit/forge/domain"
)

// CycloneDXBOM is the CycloneDX 1.5 JSON root document.
type CycloneDXBOM struct {
	BOMFormat    string            `json:"bomFormat"`
	SpecVersion  string            `json:"specVersion"`
	SerialNumber string            `json:"serialNumber"`
	Version      int               `json:"version"`
	Metadata     CycloneDXMetadata `json:"metadata"`
	Components   []CycloneDXComp   `json:"components"`
	Dependencies []CycloneDXDep    `json:"dependencies,omitempty"`
}

// CycloneDXMetadata describes generation timestamp, tool, and root component.
type CycloneDXMetadata struct {
	Timestamp string         `json:"timestamp"`
	Tools     []CycloneDXKV  `json:"tools,omitempty"`
	Component *CycloneDXComp `json:"component,omitempty"`
}

// CycloneDXKV is a generic key/value or tool descriptor in CycloneDX JSON.
type CycloneDXKV struct {
	Vendor  string `json:"vendor,omitempty"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Value   string `json:"value,omitempty"`
	Alg     string `json:"alg,omitempty"`
	Content string `json:"content,omitempty"`
	Type    string `json:"type,omitempty"`
	URL     string `json:"url,omitempty"`
}

// CycloneDXLicense represents a CycloneDX license expression choice.
type CycloneDXLicense struct {
	Expression string `json:"expression,omitempty"`
}

// CycloneDXComp represents one CycloneDX 1.5 component.
type CycloneDXComp struct {
	BOMRef             string             `json:"bom-ref,omitempty"`
	Type               string             `json:"type"`
	Name               string             `json:"name"`
	Version            string             `json:"version,omitempty"`
	Description        string             `json:"description,omitempty"`
	Scope              string             `json:"scope,omitempty"`
	PURL               string             `json:"purl,omitempty"`
	Hashes             []CycloneDXKV      `json:"hashes,omitempty"`
	Licenses           []CycloneDXLicense `json:"licenses,omitempty"`
	ExternalReferences []CycloneDXKV      `json:"externalReferences,omitempty"`
	Properties         []CycloneDXKV      `json:"properties,omitempty"`
}

// CycloneDXDep links a component ref to its dependency refs.
type CycloneDXDep struct {
	Ref       string   `json:"ref"`
	DependsOn []string `json:"dependsOn,omitempty"`
}

// ToCycloneDX converts a domain.SBOMDocument into a CycloneDX 1.5 BOM.
func ToCycloneDX(doc domain.SBOMDocument) CycloneDXBOM {
	ts := doc.GeneratedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	projName := doc.Project.Name
	rootRef := "forge:project:" + projName
	if projName == "" {
		projName = "unnamed"
		rootRef = "forge:project:root"
	}
	bom := CycloneDXBOM{
		BOMFormat:    "CycloneDX",
		SpecVersion:  "1.5",
		SerialNumber: "urn:uuid:" + newUUIDv4(),
		Version:      1,
		Metadata: CycloneDXMetadata{
			Timestamp: ts.Format(time.RFC3339),
			Tools:     []CycloneDXKV{{Vendor: "supanadit", Name: "forge", Version: doc.ToolVersion}},
			Component: &CycloneDXComp{
				BOMRef:      rootRef,
				Type:        "application",
				Name:        projName,
				Description: doc.Project.Description,
			},
		},
		Components: make([]CycloneDXComp, 0, len(doc.Components)),
	}
	for _, c := range doc.Components {
		comp := CycloneDXComp{
			BOMRef: c.Ref, Type: c.Type, Name: c.Name,
			Version: c.Version, Scope: c.Scope, PURL: c.PURL,
		}
		for _, h := range c.Hashes {
			comp.Hashes = append(comp.Hashes, CycloneDXKV{Alg: h.Alg, Content: h.Content})
		}
		for _, l := range c.Licenses {
			comp.Licenses = append(comp.Licenses, CycloneDXLicense{Expression: l})
		}
		if c.DownloadURL != "" {
			comp.ExternalReferences = append(comp.ExternalReferences, CycloneDXKV{Type: "distribution", URL: c.DownloadURL})
		}
		if c.VCSURL != "" {
			comp.ExternalReferences = append(comp.ExternalReferences, CycloneDXKV{Type: "vcs", URL: c.VCSURL})
		}
		if len(c.Properties) > 0 {
			keys := make([]string, 0, len(c.Properties))
			for k := range c.Properties {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				comp.Properties = append(comp.Properties, CycloneDXKV{Name: k, Value: c.Properties[k]})
			}
		}
		bom.Components = append(bom.Components, comp)
	}
	for _, d := range doc.Dependencies {
		bom.Dependencies = append(bom.Dependencies, CycloneDXDep{Ref: d.Ref, DependsOn: d.DependsOn})
	}
	return bom
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
