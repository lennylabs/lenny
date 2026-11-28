// SPDX-License-Identifier: MIT

package sessionserver

import (
	"net/http"
	"time"

	"github.com/lennylabs/lenny/pkg/session/sessionstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
)

// uploadDigestField is the §7.1 body field that carries the digest of the
// upload token a client generated.
const uploadDigestField = "uploadTokenDigest"

// requireUploadDigest refuses a request that opens an upload phase without
// a digest in the §7.1 format: 64 lowercase hexadecimal characters. It
// writes 400 VALIDATION_ERROR naming the field in details.fields[].field and
// returns false.
//
// spec: §7.1 (uploadToken format and security properties); §15.1 (REST API)
// Upload token digest.
func (s *Server) requireUploadDigest(w http.ResponseWriter, digest string) bool {
	switch {
	case digest == "":
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "uploadTokenDigest is required",
			uploadDigestDetails(""))
		return false
	case !uploadtoken.ValidDigest(digest):
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
			"uploadTokenDigest must be the lowercase hexadecimal SHA-256 of the upload token, 64 characters",
			uploadDigestDetails(""))
		return false
	}
	return true
}

// refuseUploadDigestField answers a request that carries uploadTokenDigest
// on a route that opens no upload phase, such as POST /v1/sessions/start.
//
// spec: §7.1 (uploadToken format and security properties)
func (s *Server) refuseUploadDigestField(w http.ResponseWriter) {
	s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
		"uploadTokenDigest is accepted only by the operations that open an upload phase",
		uploadDigestDetails(""))
}

// writeUploadDigestInUse answers a create whose digest another session of
// the same tenant and user records while that session is in created or
// finalizing. The refusal names no session.
//
// spec: §7.1 (uploadToken format and security properties)
func (s *Server) writeUploadDigestInUse(w http.ResponseWriter) {
	s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
		"uploadTokenDigest is in use by another session of the caller; generate a new upload token",
		uploadDigestDetails(UploadDigestInUseReason))
}

// UploadDigestInUseReason is the details.reason of the §7.1 refusal of a
// digest in use, which §11.5 leaves unstored.
const UploadDigestInUseReason = "digest_in_use"

// uploadDigestDetails returns the §15.1 details of a refusal of the
// uploadTokenDigest field, with reason when it is set.
func uploadDigestDetails(reason string) map[string]any {
	d := map[string]any{"fields": []map[string]string{{"field": uploadDigestField}}}
	if reason != "" {
		d["reason"] = reason
	}
	return d
}

// openUploadPhase records the §7.1 upload phase on a row that is not yet
// persisted: the client's digest, the expiry at the row's creation time plus
// the upload token lifetime, and the marker secret.
//
// spec: §7.1 (uploadToken format and security properties)
func (s *Server) openUploadPhase(row *sessionstore.Session, digest string) {
	row.UploadTokenDigest = digest
	row.UploadTokenExpiry = row.CreatedAt.Add(s.uploadTokenLifetime())
	row.UploadPhase = sessionstore.UploadPhaseSecret
}

// uploadTokenLifetime is the configured upload token lifetime, or
// uploadtoken.DefaultTTL when none is configured.
//
// spec: §7.1 (uploadToken format and security properties) TTL.
func (s *Server) uploadTokenLifetime() time.Duration {
	if s.uploadTokenTTL > 0 {
		return s.uploadTokenTTL
	}
	return uploadtoken.DefaultTTL
}
