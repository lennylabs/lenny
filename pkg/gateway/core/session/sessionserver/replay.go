// SPDX-License-Identifier: MIT

package sessionserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/lennylabs/lenny/pkg/api/v1/session"
	pkgauth "github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/sandbox/isolation"
	"github.com/lennylabs/lenny/pkg/session/sessionstore"
)

// ReplayMode is the §15.1 replay mode enum.
type ReplayMode string

const (
	// ReplayPromptHistory replays the source transcript as the
	// initial message sequence into a fresh session.
	ReplayPromptHistory ReplayMode = "prompt_history"
	// ReplayWorkspaceDerive starts from the source workspace with no
	// pre-loaded prompt history — equivalent to derive with a
	// substituted runtime.
	ReplayWorkspaceDerive ReplayMode = "workspace_derive"
)

// ReplayRequest is the §15.1 POST /v1/sessions/{id}/replay body.
type ReplayRequest struct {
	ReplayMode              ReplayMode        `json:"replayMode,omitempty"`
	TargetRuntime           string            `json:"targetRuntime"`
	TargetPool              string            `json:"targetPool,omitempty"`
	TargetIsolationProfile  isolation.Profile `json:"targetIsolationProfile,omitempty"`
	AllowIsolationDowngrade bool              `json:"allowIsolationDowngrade,omitempty"`
	EvalRef                 string            `json:"evalRef,omitempty"`
	TicketID                string            `json:"ticketId,omitempty"`
	// UploadTokenDigest is the required §7.1 digest of the upload token
	// the client generated for the replayed session. The replayed row
	// never takes the source session's digest.
	UploadTokenDigest string `json:"uploadTokenDigest,omitempty"`
}

// ReplayResponse is the §15.1 replay reply.
type ReplayResponse struct {
	SessionResponse

	ReplayMode      string `json:"replayMode"`
	ParentSessionID string `json:"parentSessionId"`
}

// handleReplay implements POST /v1/sessions/{id}/replay per §15.1.
//
// Replay creates a new session against `targetRuntime` from a
// terminal source session. The two §15.1 modes:
//
//   - prompt_history (default): the source workspace snapshot is
//     copied and the source transcript is replayed as the initial
//     message sequence.
//   - workspace_derive: the source workspace snapshot is copied with
//     no pre-loaded prompt history (derive with a substituted
//     runtime).
//
// The §15.1 SEC-001 monotonicity rule applies whenever the resolved
// target pool's isolation profile differs from the source session's
// — the platform-admin override mirrors the derive path.
func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request) {
	if !s.requireActiveUser(w, r) {
		return
	}
	tenantID := s.resolveTenant(r)
	if !s.requireSessionQuota(w, r, tenantID) {
		return
	}
	if !s.requirePolicyChain(w, r, tenantID) {
		return
	}
	sourceID := r.PathValue("id")

	source, err := s.store.Get(r.Context(), tenantID, sourceID)
	if err != nil {
		if errors.Is(err, sessionstore.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "session not found", nil)
			return
		}
		s.writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		return
	}
	// spec: §12.8 (Processing restriction during erasure (GDPR Article
	// 18)) — the source session's owner, when restricted, refuses the
	// replay before the isolation-downgrade audit event and the insert.
	if !s.requireSourceOwnerNotRestricted(w, r, tenantID, source.UserID) {
		return
	}

	var req ReplayRequest
	body := jsonReader(w, r)
	defer body.Close()
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "request body is not valid JSON", nil)
		return
	}
	if req.ReplayMode == "" {
		req.ReplayMode = ReplayPromptHistory
	}
	if req.ReplayMode != ReplayPromptHistory && req.ReplayMode != ReplayWorkspaceDerive {
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
			"replayMode must be prompt_history or workspace_derive",
			map[string]any{"fields": []map[string]string{{"field": "replayMode"}}})
		return
	}
	if req.TargetRuntime == "" {
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "targetRuntime is required",
			map[string]any{"fields": []map[string]string{{"field": "targetRuntime"}}})
		return
	}
	// spec: §7.1 (uploadToken format and security properties); §15.1
	// (Session Replay Semantics) — replay opens an upload phase for the new
	// session, so it requires the digest of the upload token the client
	// generated, as create does.
	if !s.requireUploadDigest(w, req.UploadTokenDigest) {
		return
	}

	// §15.1: replay requires a terminal source session with a
	// resolvable workspace snapshot.
	if !session.IsTerminal(source.State) {
		s.writeError(w, http.StatusConflict, "REPLAY_ON_LIVE_SESSION",
			"replay requires a terminal source session",
			map[string]any{"currentState": string(source.State)})
		return
	}
	if source.WorkspaceSnapshot == nil || source.WorkspaceSnapshot.Ref == "" {
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
			"source session has no resolvable workspace snapshot",
			map[string]any{"fields": []map[string]string{{"field": "sourceSessionId"}}})
		return
	}
	// spec: §15.1 (Session Replay Semantics) — targetRuntime must be a
	// registered runtime with the source session's executionMode; a
	// different mode answers 400 INCOMPATIBLE_RUNTIME. It runs before the
	// targetPool check, whose pool must be backed by this runtime.
	if !s.requireReplayRuntimeCompatible(w, r, source, req.TargetRuntime) {
		return
	}

	// §15.1 SEC-001 monotonicity — same rule as derive.
	target := req.TargetIsolationProfile
	if target == "" {
		target = source.IsolationProfile
	}
	if !isolation.IsValid(target) {
		s.writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
			fmt.Sprintf("targetIsolationProfile %q is not a recognised §5.3 profile", target),
			map[string]any{"fields": []map[string]string{{"field": "targetIsolationProfile"}}})
		return
	}
	// spec: §15.1 (Session Replay Semantics) — targetPool "Must be a pool
	// backed by targetRuntime", and the replayed session claims a pod pinned
	// to it, so a named targetPool passes the same selection check as a
	// create-body pool (§14.1 CreateSessionRequest.pool, §4
	// pool_tenant_access): 400 VALIDATION_ERROR for a pool that does not
	// exist, is not backed by targetRuntime, or does not satisfy the target
	// profile, and 403 FORBIDDEN for a pool the tenant holds no grant on. It
	// runs before the downgrade audit event, the reservation, and the copy.
	if !s.requirePoolSelectable(w, r, tenantID, req.TargetRuntime, string(target), req.TargetPool, "targetPool") {
		return
	}
	principal, _ := getPrincipal(r)
	if !isolation.AtLeastAsRestrictive(target, source.IsolationProfile) {
		if !req.AllowIsolationDowngrade {
			s.writeError(w, http.StatusUnprocessableEntity, "ISOLATION_MONOTONICITY_VIOLATED",
				"target pool's isolation profile is weaker than the source session's",
				map[string]any{
					"sourceIsolationProfile": string(source.IsolationProfile),
					"targetIsolationProfile": string(target),
					"targetPool":             req.TargetPool,
				})
			return
		}
		if !principal.HasRole(pkgauth.RolePlatformAdmin) {
			s.writeError(w, http.StatusForbidden, "FORBIDDEN",
				"allowIsolationDowngrade=true requires the platform-admin role", nil)
			return
		}
		if s.deriveAuditSink != nil {
			s.deriveAuditSink.EmitDeriveIsolationDowngrade(r.Context(), DeriveIsolationDowngradeEvent{
				SourceSessionID:        source.ID,
				SourceIsolationProfile: source.IsolationProfile,
				TargetPool:             req.TargetPool,
				TargetIsolationProfile: target,
				AuthorizingUserSubject: principal.Subject,
				TicketID:               req.TicketID,
				TenantID:               tenantID,
			})
		}
	}

	now := s.clock()
	replayedID := s.idFn()
	// spec: §12.8 (Lifecycle fence and drain) — reserve the new ID for the
	// owner before any object is copied under it, as derive does, so the
	// owner's erasure reaches the copy even when the insert never runs.
	if !s.reserveDerivedSession(w, r, tenantID, source.UserID, replayedID) {
		return
	}
	// spec: §15.1 (Session Replay Semantics) — under prompt_history the
	// workspace is populated with the source's sealed final snapshot (or
	// its last checkpoint), and workspace_derive is equivalent to derive.
	// Both modes therefore copy the snapshot under the replayed session's
	// own prefix, as §7.1 (Derive copy semantics) states for derive, and
	// store the ref of the copy. A copy that cannot run fails the replay
	// rather than storing a ref with no object behind it.
	replayedRef, cerr := s.copyWorkspaceSnapshot(r.Context(), source, replayedID, now)
	if cerr != nil {
		s.undoDerivedWrites(r.Context(), tenantID, replayedID)
		s.writeSnapshotCopyError(w, cerr, source.WorkspaceSnapshot.Ref)
		return
	}
	replayed := sessionstore.Session{
		ID:                replayedID,
		TenantID:          tenantID,
		UserID:            source.UserID, // spec: §10.2 (Session ownership) rule 2
		State:             session.StateCreated,
		CreatedAt:         now,
		UpdatedAt:         now,
		RuntimeRef:        req.TargetRuntime,
		PoolRef:           req.TargetPool,
		Pool:              req.TargetPool,
		IsolationProfile:  target,
		WorkspaceSnapshot: copySnapshotRef(source.WorkspaceSnapshot, replayedRef),
		// spec: §15.1 (Session Replay Semantics), §12.8 step 16, §4.5
		// (Workspace lineage) — a replayed session is a new root with no
		// delegation parent; its lineage to the source is the
		// parent_workspace_ref.
		ParentWorkspaceRef: source.WorkspaceSnapshot.Ref,
	}
	// spec: §15.1 (Session Replay Semantics), §7.1 (Atomicity of session
	// creation (steps 2–8)) — the replayed session proceeds through the
	// standard lifecycle, so it claims its warm pod (or reserves its slot)
	// before the insert, as POST /v1/sessions and derive do. A claim failure
	// undoes the copy and the reservation and answers the create path's
	// claim-failure envelope with no session_id.
	createClaim, ok := s.claimDerivedRow(w, r, &replayed)
	if !ok {
		s.undoDerivedWrites(r.Context(), tenantID, replayedID)
		return
	}
	// spec: §7.1 (uploadToken format and security properties); §15.1
	// (Session Replay Semantics) — the replayed row records the client's
	// digest and never the source session's.
	s.openUploadPhase(&replayed, req.UploadTokenDigest)
	if err := s.insertReplayed(r.Context(), replayed, source.ID, req.ReplayMode); err != nil {
		// spec: §7.1 (Atomicity of session creation (steps 2–8)) — every
		// insert failure releases the create-time claim.
		s.rollbackClaim(r.Context(), createClaim, replayedID)
		// spec: §7.1 (uploadToken format and security properties) — a
		// digest another live session of the user records inserts nothing.
		if errors.Is(err, sessionstore.ErrUploadDigestInUse) {
			s.undoDerivedWrites(r.Context(), tenantID, replayedID)
			s.writeUploadDigestInUse(w)
			return
		}
		// spec: §12.8 (Lifecycle fence and drain) — the fence over the
		// tenant and the new owner, or a reservation the owner's erasure
		// ended, undoes the snapshot copy, releases the reservation, and
		// answers 403. Any other insert error, including a transcript copy
		// error that rolls the row back, keeps the objects and the
		// reservation, as derive does, and answers 500.
		var ref *sessionstore.CreationRefusal
		if errors.As(err, &ref) {
			s.undoDerivedWrites(r.Context(), tenantID, replayedID)
			s.writeCreationRefusal(w, ref)
			return
		}
		s.writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		return
	}

	resp := ReplayResponse{
		SessionResponse: toResponse(replayed),
		ReplayMode:      string(req.ReplayMode),
		ParentSessionID: source.ID,
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

// insertReplayed inserts the replayed session row, whose ID was reserved
// before the snapshot copy. A prompt_history replay with a transcript store
// wired copies the source transcript into the new session in the insert
// transaction, under the creation fence, so the copied entries exist only
// when the row committed and a copy error leaves neither. Any other replay
// inserts the row alone. Both inserts consume the reservation and refuse a
// row whose reservation the owner's erasure ended.
// spec: §12.8 (Lifecycle fence and drain), §15.1 (REST API).
func (s *Server) insertReplayed(ctx context.Context, replayed sessionstore.Session, sourceID string, mode ReplayMode) error {
	if mode == ReplayPromptHistory && s.transcripts != nil {
		return s.store.CreateWithTranscript(ctx, replayed, sourceID)
	}
	return s.store.CreateReserved(ctx, replayed)
}
