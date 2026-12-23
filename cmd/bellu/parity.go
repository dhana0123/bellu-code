package main

// Parity/test hook. Everything in this file is inert unless the environment
// variable BELLU_PARITY_PROVIDER is exactly "fake". The Parity_Suite
// (tools/parity) sets it so the browser checks run against a scripted provider
// and seeded data without any model inference service or network endpoint
// (Requirement 20.3).
//
// With the hook on:
//   - BELLU_PARITY_PROVIDER_SCRIPT is read as a `fake` provider script and the
//     provider is registered under the id "fake". It sends no network request.
//   - BELLU_MODEL defaults to "fake/fake" so a session turn needs no model
//     choice.
//   - BELLU_PARITY_SEED_DIR is read for findings.json, bom.cdx.json and
//     scanners.json, which are written to the findings store, the SBOM store
//     and the scan root set.
//   - A placeholder key is stored for the "fake" provider and first-run setup
//     is marked finished, so the app opens on Home instead of onboarding.
//
// With the hook off nothing here reads a file, registers a provider or writes
// data.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dhana0123/bellu-code/internal/bom"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph/identity"
	"github.com/dhana0123/bellu-code/internal/graph/schema"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/scanners/sbomstore"
)

const (
	parityProviderEnv = "BELLU_PARITY_PROVIDER"
	parityScriptEnv   = "BELLU_PARITY_PROVIDER_SCRIPT"
	paritySeedEnv     = "BELLU_PARITY_SEED_DIR"
	parityModel       = "fake/fake"
)

// parityHook holds the paths of an active hook.
type parityHook struct{ script, seedDir string }

// parityFromEnv returns the active hook, or nil when BELLU_PARITY_PROVIDER is
// not "fake".
func parityFromEnv(getenv func(string) string) *parityHook {
	if getenv(parityProviderEnv) != "fake" {
		return nil
	}
	return &parityHook{script: getenv(parityScriptEnv), seedDir: getenv(paritySeedEnv)}
}

// defaultModel makes "fake/fake" the configured model unless one is set. It
// must run before the configuration loads. Safe on nil.
func (h *parityHook) defaultModel(getenv func(string) string, setenv func(k, v string) error) error {
	if h == nil || getenv("BELLU_MODEL") != "" {
		return nil
	}
	return setenv("BELLU_MODEL", parityModel)
}

// registerProvider registers the scripted `fake` provider. Safe on nil.
func (h *parityHook) registerProvider(reg *provider.Registry) error {
	if h == nil {
		return nil
	}
	if h.script == "" {
		return errors.New("parity: " + parityScriptEnv + " is not set")
	}
	p, err := fake.Load(h.script)
	if err != nil {
		return fmt.Errorf("parity: provider script: %w", err)
	}
	return reg.Register(p)
}

// finishSetup connects the "fake" provider with a placeholder key (it never
// sends one anywhere) and records first-run setup as finished. Safe on nil.
func (h *parityHook) finishSetup(ctx context.Context, creds interface {
	Set(string, credential.Credential) error
}, store interface {
	Finish(context.Context) (session.SetupState, error)
}) error {
	if h == nil {
		return nil
	}
	if err := creds.Set("fake", credential.Credential{Type: credential.TypeKey, Key: credential.Secret("parity")}); err != nil {
		return fmt.Errorf("parity: provider credential: %w", err)
	}
	if _, err := store.Finish(ctx); err != nil {
		return fmt.Errorf("parity: setup: %w", err)
	}
	return nil
}
// seed writes the seed findings, the BOM components and the scan roots.
// Repeated calls leave the same data. Safe on nil.
func (h *parityHook) seed(ctx context.Context, fnd *findingsWiring) error {
	if h == nil {
		return nil
	}
	if h.seedDir == "" {
		return errors.New("parity: " + paritySeedEnv + " is not set")
	}
	if fnd == nil {
		return errors.New("parity: the findings store is unavailable")
	}
	// Scanners: each entry is a scan root; paths are relative to the parent of
	// the seed directory.
	var sc struct {
		Scanners []struct {
			Target struct{ Path string }
		}
	}
	if err := readJSON(filepath.Join(h.seedDir, "scanners.json"), &sc); err != nil {
		return err
	}
	if len(sc.Scanners) == 0 {
		return errors.New("parity: scanners.json lists no scanner")
	}
	asset := ""
	for _, s := range sc.Scanners {
		root, err := filepath.Abs(filepath.Join(h.seedDir, "..", s.Target.Path))
		if err != nil {
			return err
		}
		if _, _, err := fnd.roots.Add(ctx, root, belluscan.SourceAPI); err != nil {
			return fmt.Errorf("parity: scan root: %w", err)
		}
		if asset == "" {
			id, err := identity.Hash("repository", map[string]string{"path": root})
			if err != nil {
				return err
			}
			asset = string(id)
		}
	}
	// BOM components of the first root.
	var doc struct {
		Components []struct {
			Type     string `json:"type"`
			Name     string `json:"name"`
			Version  string `json:"version"`
			Purl     string `json:"purl"`
			Licenses []struct {
				License struct {
					ID string `json:"id"`
				} `json:"license"`
			} `json:"licenses"`
		} `json:"components"`
	}
	if err := readJSON(filepath.Join(h.seedDir, "bom.cdx.json"), &doc); err != nil {
		return err
	}
	if len(doc.Components) == 0 {
		return errors.New("parity: bom.cdx.json lists no component")
	}
	sb := bom.SBOM{Subject: "seed/app"}
	for _, c := range doc.Components {
		p := bom.Package{Type: c.Type, Name: c.Name}
		if c.Version != "" {
			v := c.Version
			p.Version = &v
		}
		if c.Purl != "" {
			u := c.Purl
			p.Purl = &u
			p.Ecosystem = purlType(c.Purl)
		}
		for _, l := range c.Licenses {
			if l.License.ID != "" {
				p.Licenses = append(p.Licenses, l.License.ID)
			}
		}
		sb.Packages = append(sb.Packages, p)
	}
	if err := sbomstore.New(fnd.db).Put(ctx, asset, "seed", sb); err != nil {
		return fmt.Errorf("parity: sbom: %w", err)
	}
	// Findings.
	var raw struct {
		Findings []struct {
			ID          string                 `json:"id"`
			RuleID      string                 `json:"rule_id"`
			Title       string                 `json:"title"`
			Description string                 `json:"description"`
			Type        string                 `json:"type"`
			Severity    string                 `json:"severity"`
			Source      string                 `json:"source"`
			Evidence    []findings.EvidenceRef `json:"evidence"`
		} `json:"findings"`
	}
	if err := readJSON(filepath.Join(h.seedDir, "findings.json"), &raw); err != nil {
		return err
	}
	if len(raw.Findings) == 0 {
		return errors.New("parity: findings.json lists no finding")
	}
	now := time.Now().UTC()
	var fs []findings.Finding
	for _, f := range raw.Findings {
		fs = append(fs, findings.Finding{
			ID: f.ID, RuleID: f.RuleID, Title: f.Title, Description: f.Description,
			Category: schema.OvVuln, Type: findings.Type(f.Type), Severity: findings.Severity(f.Severity),
			Status: findings.StatusOpen, AssetID: asset, Evidence: f.Evidence,
			FirstSeen: now, LastSeen: now, Source: f.Source,
		})
	}
	if _, err := fnd.store.Report(ctx, findings.ScanRef{JobID: "parity-seed"}, fs); err != nil {
		return fmt.Errorf("parity: findings: %w", err)
	}
	return nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("parity: %w", err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parity: %s: %w", filepath.Base(path), err)
	}
	return nil
}

// purlType returns the type of a package URL: "npm" for "pkg:npm/lodash@1".
func purlType(purl string) string {
	const pre = "pkg:"
	if len(purl) <= len(pre) || purl[:len(pre)] != pre {
		return ""
	}
	rest := purl[len(pre):]
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' {
			return rest[:i]
		}
	}
	return ""
}
