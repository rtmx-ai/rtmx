package mcp

import (
	"os"
	"path/filepath"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/refs"
)

// attestationReadTools are tools that never save the database, so an
// in-memory effective-status view is safe (REQ-MONO-072i).
var attestationReadTools = map[string]bool{
	"status": true, "backlog": true, "health": true, "deps": true,
	"markers": true, "next": true, "context": true, "webs": true,
	"hygiene": true, "cycles": true,
}

func (s *Server) attestationMode() broker.Mode {
	if s.cfg == nil {
		return broker.ModeAdvisory
	}
	mode, err := broker.ParseMode(s.cfg.RTMX.Verify.Attestation)
	if err != nil {
		// A malformed mode must not silently weaken the guarantee.
		return broker.ModeRequired
	}
	return mode
}

func (s *Server) attestationRequired() bool {
	return s.attestationMode() == broker.ModeRequired
}

// projectDir is the directory git operations run in: the parent of .rtmx, or
// the database's own directory for other layouts.
func (s *Server) projectDir() string {
	dir := filepath.Dir(s.dbPath)
	if filepath.Base(dir) == ".rtmx" {
		return filepath.Dir(dir)
	}
	return dir
}

// applyAttestationView rewrites unattested COMPLETE rows to PARTIAL in memory
// when attestation is required. Advisory mode leaves the data unchanged.
func (s *Server) applyAttestationView(db *database.Database) {
	if !s.attestationRequired() {
		return
	}
	ev := broker.Evaluator{
		ProjectDir:    s.projectDir(),
		Store:         attestation.Store{Dir: filepath.Join(filepath.Dir(s.dbPath), "attestations")},
		PublicKeyPath: os.Getenv(broker.EnvVerifierPubKey),
		RegistryDir:   os.Getenv(broker.EnvVerifierRegistry),
		CatalogDir:    os.Getenv(broker.EnvVerifierCatalog),
		Mode:          broker.ModeRequired,
		Exempt:        refs.IsParent,
	}
	ev.ApplyView(db)
}

// applyReferenceView rewrites COMPLETE rows whose test reference does not
// resolve to PARTIAL in memory (REQ-MONO-072c). It applies in every
// attestation mode: a stale reference is never evidence of completion.
func (s *Server) applyReferenceView(db *database.Database) {
	s.referenceResolver().ApplyView(db)
}

// referenceResolver resolves test references against the project root and any
// enclosing workspace root.
func (s *Server) referenceResolver() refs.Resolver {
	root := s.projectDir()
	return refs.Resolver{Root: root, Fallbacks: config.ResolverFallbacks(root)}
}
