package broker

import (
	"crypto/ed25519"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
)

// EffectiveStatus is the status readers must use (REQ-MONO-069f / 069g).
// A CSV COMPLETE cell counts only when the attestation signature verifies.
func EffectiveStatus(csvStatus database.Status, rec *attestation.Record, pub ed25519.PublicKey) database.Status {
	if csvStatus != database.StatusComplete {
		return csvStatus
	}
	if rec == nil || len(pub) != ed25519.PublicKeySize {
		return database.StatusPartial
	}
	if err := attestation.Verify(pub, *rec); err != nil {
		return database.StatusPartial
	}
	return database.StatusComplete
}

// EffectiveStatusWithReference additionally requires that the row's test
// reference resolves (REQ-MONO-072c). It mirrors rtmx-sync's
// effective_status(..., reference_resolved=).
func EffectiveStatusWithReference(csvStatus database.Status, rec *attestation.Record, pub ed25519.PublicKey, referenceResolved bool) database.Status {
	if csvStatus == database.StatusComplete && !referenceResolved {
		return database.StatusPartial
	}
	return EffectiveStatus(csvStatus, rec, pub)
}
