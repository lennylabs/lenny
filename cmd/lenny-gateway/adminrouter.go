// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/audit/auditretention"
	"github.com/lennylabs/lenny/pkg/audit/auditscope"
	"github.com/lennylabs/lenny/pkg/audit/auditstore"
	"github.com/lennylabs/lenny/pkg/audit/deploymentconfigstore"
	"github.com/lennylabs/lenny/pkg/audit/jwtaudit"
	"github.com/lennylabs/lenny/pkg/audit/ocsf"
	"github.com/lennylabs/lenny/pkg/billing/correctionstore"
	correctionpg "github.com/lennylabs/lenny/pkg/billing/correctionstore/pgstore"
	"github.com/lennylabs/lenny/pkg/clockinject"
	"github.com/lennylabs/lenny/pkg/controller/tenantdeletion"
	"github.com/lennylabs/lenny/pkg/credential/credentialpoolstore"
	"github.com/lennylabs/lenny/pkg/credential/impersonation"
	revocationprop "github.com/lennylabs/lenny/pkg/credential/revocation/propagator"
	"github.com/lennylabs/lenny/pkg/delegation/delegationpolicystore"
	"github.com/lennylabs/lenny/pkg/events"
	"github.com/lennylabs/lenny/pkg/events/eventbuffer"
	"github.com/lennylabs/lenny/pkg/gateway/api/admin"
	"github.com/lennylabs/lenny/pkg/gateway/api/admintoken"
	"github.com/lennylabs/lenny/pkg/gateway/api/admintoken/k8ssecret"
	"github.com/lennylabs/lenny/pkg/gateway/connectors/connectorauthz"
	"github.com/lennylabs/lenny/pkg/gateway/connectors/connectorcredstore"
	"github.com/lennylabs/lenny/pkg/gateway/connectors/connectorinvoke"
	"github.com/lennylabs/lenny/pkg/gateway/core/adminops"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/bindrelease"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	credrenewalprop "github.com/lennylabs/lenny/pkg/gateway/credentials/credrenewal/propagator"
	"github.com/lennylabs/lenny/pkg/gateway/credentials/leaserevoke"
	"github.com/lennylabs/lenny/pkg/gateway/experiment/experimentsticky"
	"github.com/lennylabs/lenny/pkg/gateway/llmproxy/semanticcache"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/delegation"
	delegationbudgetpg "github.com/lennylabs/lenny/pkg/gateway/platformtools/delegationbudget/pgstore"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/elicitationfloor"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/leasecontrol"
	"github.com/lennylabs/lenny/pkg/gateway/replica/gatewaymetrics"
	"github.com/lennylabs/lenny/pkg/gateway/runtime/externaladapterstore"
	"github.com/lennylabs/lenny/pkg/gateway/session/memorystore"
	"github.com/lennylabs/lenny/pkg/kms/rekey"
	"github.com/lennylabs/lenny/pkg/legalholdescrow"
	"github.com/lennylabs/lenny/pkg/legalholdescrow/blobescrow"
	legalholdescrowpg "github.com/lennylabs/lenny/pkg/legalholdescrow/pgstore"
	"github.com/lennylabs/lenny/pkg/mtls/carotation"
	"github.com/lennylabs/lenny/pkg/mtls/carotationstore"
	carotationpg "github.com/lennylabs/lenny/pkg/mtls/carotationstore/pgstore"
	"github.com/lennylabs/lenny/pkg/policy/interceptor"
	"github.com/lennylabs/lenny/pkg/policy/interceptor/interceptorstore"
	"github.com/lennylabs/lenny/pkg/policy/ratelimit"
	"github.com/lennylabs/lenny/pkg/preflight"
	preflightinfra "github.com/lennylabs/lenny/pkg/preflight/infra"
	"github.com/lennylabs/lenny/pkg/quota/quotacheckpoint"
	"github.com/lennylabs/lenny/pkg/quota/quotafailopen"
	"github.com/lennylabs/lenny/pkg/quota/quotastore"
	"github.com/lennylabs/lenny/pkg/recommendations"
	"github.com/lennylabs/lenny/pkg/runtime/poolstatus"
	"github.com/lennylabs/lenny/pkg/runtime/runtimeupgrade"
	"github.com/lennylabs/lenny/pkg/runtime/runtimeupgradestore"
	runtimeupgradepg "github.com/lennylabs/lenny/pkg/runtime/runtimeupgradestore/pgstore"
	"github.com/lennylabs/lenny/pkg/schemamigrate"
	sessioncheckpointmetapg "github.com/lennylabs/lenny/pkg/session/sessioncheckpointmeta/pgstore"
	"github.com/lennylabs/lenny/pkg/storage/deadletterredaction"
	"github.com/lennylabs/lenny/pkg/storage/erasure"
	"github.com/lennylabs/lenny/pkg/storage/erasurejob"
	erasurepg "github.com/lennylabs/lenny/pkg/storage/erasurejob/pgstore"
	"github.com/lennylabs/lenny/pkg/storage/erasurejob/saltlockpg"
	"github.com/lennylabs/lenny/pkg/storage/issuedtokenstore"
	"github.com/lennylabs/lenny/pkg/tenancy/customrolestore"
	"github.com/lennylabs/lenny/pkg/tenancy/environmentstore"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantaccessstore"
	"github.com/lennylabs/lenny/pkg/tenantkms"
)

// sequenceProvisioningAdminOptions threads the CREATE-privileged DDL pools into
// the admin Router options so the tenant-provisioning helper (S4) can create the
// per-tenant billing_seq_/audit_seq_ sequences on the instance where
// billing_events and audit_log live, plus the primary the §13.3 issued-token
// write-before-issue path seals its audit row on. It takes the caller-built base
// options (Clock, Audit, Metrics, DevMode) and fills the sequence-provisioning
// fields from the wiring struct, so the field wiring is a single
// tier-1-testable statement rather than an assignment buried in the
// startup-only NewRouter chain. Both DDL pools are nil in the in-memory /
// SQLite topology (no DDL DSN), where no Postgres sequence is used; the
// provisioning helper treats a nil billing/audit DDL pool as "no provisioning".
//
// spec: §12.3, §15.1. F-11.2.10.
func (w *gatewayWiring) sequenceProvisioningAdminOptions(base admin.Options) admin.Options {
	base.BillingAuditDDLPool = w.billingAuditDDLPool
	base.PrimaryDDLPool = w.primaryDDLPool
	return base
}

func (w *gatewayWiring) buildAdminRouter(
	adminFlags *admin.Flags,
	tokenFlags *admintoken.Flags,
	gwMetrics *gatewaymetrics.Metrics,
	delegationSvc *delegation.Service,
	environments environmentstore.Store,
	connectorCreds connectorcredstore.Store,
	connectorOAuth *admin.ConnectorOAuth,
	credentialRekeyJob *rekey.Job,
	policyChain *interceptor.Chain,
	auditSink admin.AuditSink,
	auditAppender audit.Appender,
	wireAudit func(*admin.Router) *admin.Router,
	adminStickyFlusher admin.StickyFlusher,
	erasureSticky *experimentsticky.RedisCache,
	deploymentConfig deploymentconfigstore.Store,
	credentialPools credentialpoolstore.Store,
	customRoles customrolestore.Store,
	delegationPolicies delegationpolicystore.Store,
	interceptors interceptorstore.Store,
	leaseBudgets *leasecontrol.StoreBudgetSource,
	opsEmitter events.EventEmitter,
	opsEventBuffer *eventbuffer.EventBuffer,
	sessionSrv *sessionserver.Server,
	tenantAccess tenantaccessstore.Store,
	auditOpsStore *auditstore.Store,
	auditPruner *auditretention.Pruner,
	auditValidator *auditscope.Validator,
	credRenewalProp *credrenewalprop.Propagator,
	elicitationFloorProvider *elicitationfloor.Provider,
	quotaCheckpointSvc *quotacheckpoint.Service,
	quotaCounter *quotastore.Counter,
	quotaFailOpenAccum *quotafailopen.Accumulator,
	revProp *revocationprop.Propagator,
) (
	connectorAuthorizer *connectorauthz.Authorizer,
	connectorInvoker *connectorinvoke.Invoker,
	ruStore runtimeupgradestore.Store,
	erasureSemanticCache *semanticcache.InMemory,
) {
	f := w.f
	// Re-bind the flags the admin-router wiring reads to their original
	// local names so the moved construct-and-wire block reads unchanged.
	devMode := f.devMode
	tenancyMode := f.tenancyMode
	interceptorWeakeningCooldownSeconds := f.interceptorWeakeningCooldownSeconds
	addr := f.addr
	auditSIEMEndpoint := f.auditSIEMEndpoint
	maxFinalizingTimeoutSeconds := f.maxFinalizingTimeoutSeconds
	multiTenant := f.multiTenant
	bearerExpectedIssuer := f.bearerExpectedIssuer
	runtimeBin := f.runtimeBin
	postgresDSN := f.postgresDSN
	redisURL := f.redisURL
	recommendationsDisabledRules := adminFlags.RecommendationsDisabledRules
	recommendationsWindowOverrides := adminFlags.RecommendationsWindowOverrides
	recommendationsDisableOnOutage := adminFlags.RecommendationsDisableOnOutage
	externalAdapterHarnessPath := adminFlags.ExternalAdapterHarnessPath
	auditPgauditEnabled := f.auditPgauditEnabled
	auditPgauditSinkEndpoint := f.auditPgauditSinkEndpoint
	llmSemanticCache := f.llmSemanticCache
	minioAccessKey := f.minioAccessKey
	minioEndpoint := f.minioEndpoint
	minioSecretKey := f.minioSecretKey
	mtlsCurrentCAID := adminFlags.MTLSCurrentCAID
	adminTokenDisabled := tokenFlags.Disabled
	adminTokenNamespace := tokenFlags.Namespace
	adminTokenSecretName := tokenFlags.SecretName
	adminTokenTenant := tokenFlags.Tenant
	billingApproverWebhookURL := adminFlags.BillingApproverWebhookURL
	billingDualControlThreshold := adminFlags.BillingDualControlThreshold
	legalHoldEscrowBucket := adminFlags.LegalHoldEscrowBucket
	tenantDeletionInterval := f.tenantDeletionInterval
	lifecycleTickBudget := f.lifecycleTickBudget
	minioBucket := f.minioBucket
	minioUseSSL := f.minioUseSSL
	opsServiceURL := adminFlags.OpsServiceURL
	billingApproverWebhookSecret := f.billingApproverWebhookSecret
	legalHoldEscrowEndpoint := adminFlags.LegalHoldEscrowEndpoint
	// ----- Admin API -----
	// delegationPolicies was constructed above so the delegation
	// admission gate (§8.2 LayerPolicy) and the admin CRUD share one
	// store handle.
	// spec: §12.5 — the §12.5 T4 KMS availability
	// probe Lifecycle, backed by the resolved §4 kms.Provider so the
	// zero-byte encrypt/decrypt round-trip uses the same provider
	// credentials a T4 artifact write would. One Lifecycle instance is
	// shared by the admin-time probe (WithKMSProbe below, F-12.5.3) and
	// the leader-elected continuous probe (the Prober wired with the GC
	// loops, F-12.5.4) so the `t4KmsLastProbeSuccessAt` admin field and
	// the `lenny_t4_kms_probe_last_success_timestamp` gauge read the
	// same recorded last-success time.
	kmsProbeLifecycle := tenantkms.NewProviderProbeLifecycle(w.kmsProvider, clockinject.Now)

	// §9.3 outbound MCP transport shared by the connector live test and
	// the §9.3 capability refresh. The §9.3
	// connector-access authorizer resolves the calling session's effective
	// delegation policy (runtime-level + §10.6 environment default) so a
	// session cannot invoke a connector its policy does not permit. The
	// client carries a bounded egress timeout because it dials untrusted
	// external endpoints.
	connectorMCPClient := connectorinvoke.New(&http.Client{Timeout: 15 * time.Second})
	connectorAuthorizer = connectorauthz.New(delegationSvc, w.sessions, environments)
	connectorInvoker = connectorinvoke.NewInvoker(w.connectors, connectorCreds, connectorMCPClient, nil, connectorAuthorizer).
		WithClock(clockinject.Now).
		// spec: §10.6 — enforce the calling session's environment
		// connectorSelector capability filter on each connector tools/call.
		// F-10.6.2.
		WithEnvironments(environments).
		// spec: §4.8 — run the PreConnectorRequest and
		// PostConnectorResponse interceptor phases on the gateway-proxied
		// connector path. All connector traffic flows through the gateway, so
		// the phases always apply. F-4.8.14.
		WithInterceptors(policyChain)

	// §25.3 capacity recommendations: the per-replica sliding-window
	// metric store backing the rules engine, plus its §25.3 metrics
	// (lenny_recommendations_generated_total and the
	// lenny_recommendations_ring_buffer_bytes gauge registered over the
	// store's current memory use). spec: §25.3.
	recommendationStore := recommendations.NewWindowStore(7 * 24 * time.Hour)
	recommendationsMetrics, err := recommendations.NewMetrics(gwMetrics.Registerer())
	if err != nil {
		log.Fatalf("lenny-gateway: §25.3 recommendation metrics: %v", err)
	}
	if err := recommendations.RegisterRingBufferBytes(gwMetrics.Registerer(), recommendationStore); err != nil {
		log.Fatalf("lenny-gateway: §25.3 recommendation ring-buffer gauge: %v", err)
	}

	// §10.3 — operator-driven cluster-internal CA rotation.
	// The stage machine is durable (carotationstore: Postgres when a pool
	// is wired, else in-memory) so an interrupted rotation resumes after a
	// restart; each committed transition emits the platform.ca_rotated
	// audit row through jwtaudit.CAObserver. Wired only when a current CA
	// id is configured (the chart sets it when mtls.enabled), leaving the
	// /v1/admin/ca-rotation routes absent on a mesh-mTLS deployment.
	// F-10.3.21.
	var caRotationMgr admin.CARotationManager
	if *mtlsCurrentCAID != "" {
		var caRotStore carotationstore.Store = carotationstore.NewMemory()
		if w.pgPool != nil {
			caRotStore = carotationpg.New(w.pgPool)
		}
		caRotOpts := []carotation.Option{}
		if auditAppender != nil {
			caRotOpts = append(caRotOpts, carotation.WithObserver(jwtaudit.NewCAObserver(auditAppender)))
		}
		mgr := carotation.NewManager(caRotStore, caRotOpts...)
		if err := mgr.EnsureInitialized(context.Background(), *mtlsCurrentCAID); err != nil {
			log.Printf("lenny-gateway: §10.3 CA-rotation init: %v", err)
		}
		caRotationMgr = mgr
	}

	// §10.5 — operator-driven RuntimeUpgrade state machine.
	// The phase is durable (runtimeupgradestore: Postgres when a pool is
	// wired, else in-memory) so a runtime image rollout survives a gateway
	// restart and resumes from the recorded phase; the previous pool spec
	// is captured from the live pool catalog for rollback (line 507). Each
	// committed transition emits the lenny_runtime_upgrade_state gauge
	// family through gwMetrics, and EmitAll primes those gauges at startup
	// so the §16.5 RuntimeUpgradeStuck alert evaluates the durable phase
	// after a restart. F-10.5.1.
	var runtimeUpgradeMgr admin.RuntimeUpgradeManager
	// ruStore is hoisted out of the construction block so the §10.5 GET /internal/runtime-upgrade/active endpoint can read the same durable record the
	// manager drives.
	ruStore = runtimeupgradestore.NewMemory()
	{
		if w.pgPool != nil {
			ruStore = runtimeupgradepg.New(w.pgPool)
		}
		mgr := runtimeupgrade.NewManager(
			ruStore,
			runtimeupgrade.WithPoolReader(poolSpecReader{store: w.pools}),
			runtimeupgrade.WithMetrics(gwMetrics),
		)
		if err := mgr.EmitAll(context.Background()); err != nil {
			log.Printf("lenny-gateway: §10.5 runtime-upgrade metric prime: %v", err)
		}
		runtimeUpgradeMgr = mgr
	}

	// spec: §12.3, §15.1 — sequenceProvisioningAdminOptions threads the
	// CREATE-privileged DDL pools and the §12.3 R-03 billing/audit-shard
	// resolvers into the admin Router options so the tenant-provisioning helper
	// creates the per-tenant billing_seq_/audit_seq_ sequences on the right
	// instance. F-11.2.10.
	adminRouter := admin.NewRouter(w.tenants, w.sequenceProvisioningAdminOptions(admin.Options{
		Clock:   clockinject.Now,
		Audit:   auditSink,
		Metrics: gwMetrics,
		DevMode: *devMode,
		// spec: §4.9 — the platform tenancy.mode the warm-pool
		// pool-registration layer-1 check gates the cross-tenant
		// credential-delivery rejections on.
		TenancyMode: *tenancyMode,
		// spec: §11.4, §12.3 — bounds the full_revoke primary re-read of a
		// cancel write that reported an error.
		PrimaryReadTimeout: *f.sessionPrimaryReadTimeout,
		// spec: §4.9 — the credentials namespace every credential-pool
		// secretRef is parsed against and stored canonical in.
		CredentialsNamespace: f.resolvedCredentialsNamespace(),
	})).
		WithKMSProbe(admin.SeamKMSProbe{Keys: adminops.TenantKeys{Probe: kmsProbeLifecycle}}).
		WithRuntimes(w.runtimes).
		WithRuntimeCapabilityOverrides(w.capOverrides).
		WithUsers(w.users).
		WithPools(w.pools).
		// §15.1: the pool-drain endpoint updates the
		// lenny_pool_draining_sessions_total gauge through gwMetrics.
		WithPoolDrainMetrics(gwMetrics).
		WithBreakers(w.breakers).
		WithConnectors(w.connectors).
		// §15.1 / §24.8 external-protocol adapter registry. The registry is
		// platform-global config (no tenant_id, like runtimes); the
		// in-memory store is the v1 backing, with Postgres as the documented
		// seam. The validate gate drives the lenny-compliance harness.
		WithExternalAdapters(externaladapterstore.NewMemory(), admin.ComplianceValidator{HarnessPath: *externalAdapterHarnessPath}).
		WithConnectorOAuth(connectorOAuth).
		// §15.1 connector live-connectivity test. The outbound MCP
		// client dials untrusted external endpoints, so it carries a
		// bounded egress timeout; the per-connector limiter enforces the
		// §15.1 10/min cap.
		WithConnectorTest(
			connectorinvoke.NewTester(connectorMCPClient),
			connectorCreds,
			ratelimit.NewMemory(),
		).
		// §9.3 connector capability inference on the sanctioned
		// outbound path. Carries the same per-connector 10/min cap as the
		// live test since it also dials the external endpoint.
		WithConnectorRefresh(connectorInvoker, ratelimit.NewMemory()).
		WithDelegationPolicies(delegationPolicies).
		// §4.8 / §15.1 external-interceptor registry CRUD; the cooldown
		// seconds it records on a weakening transition match the delegation
		// service's window. F-4.8.17.
		WithInterceptors(interceptors, *interceptorWeakeningCooldownSeconds).
		WithCredentialPools(credentialPools).
		WithCustomRoles(customRoles).
		WithTenantAccess(tenantAccess).
		WithSessions(w.sessions).
		// spec: §11.4 — the full_revoke cancel writes hold each session's
		// terminal claim, cancel its same-replica resume attempt and drain
		// its inbox and DLQ right after the write, and reclaim a cancelled
		// session that never started.
		WithRevokeHook(admin.SeamRevokeHook{Terminals: sessionSrv.AdminSeam(nil), Revocations: sessionSrv.AdminSeam(nil)}).
		WithSessionAdmin(admin.SessionTerminator{Store: w.sessions, Force: sessionSrv.AdminSeam(nil)}).
		WithInteractions(w.interactions).
		WithExperiments(w.experiments).
		WithStickyFlusher(adminStickyFlusher).
		WithEnvironments(environments).
		WithEvalResults(w.evals).
		WithEvalAggregateView(w.evalMatviewEnabled).
		WithRecommendations(recommendations.NewCapacityServiceWithConfig(
			recommendationStore,
			recommendations.Config{
				DisabledRules:             splitCSV(*recommendationsDisabledRules),
				WindowOverrides:           parseWindowOverrides(*recommendationsWindowOverrides),
				DisableOnPrometheusOutage: *recommendationsDisableOnOutage,
			},
		).WithMetrics(recommendationsMetrics))
	adminRouter = adminRouter.
		WithEventBuffer(opsEventBuffer).
		WithEventEmitter(opsEmitter)
	if caRotationMgr != nil {
		adminRouter = adminRouter.WithCARotation(caRotationMgr)
	}
	if runtimeUpgradeMgr != nil {
		adminRouter = adminRouter.WithRuntimeUpgrade(runtimeUpgradeMgr)
	}
	if w.artifactCatalog != nil {
		// §12.8(b): the durable artifact_store catalog backs
		// artifact-scoped legal holds (POST /v1/admin/legal-hold with
		// artifactId) and the artifact half of the GDPR-erasure legal-hold
		// preflight.
		adminRouter = adminRouter.WithArtifactLegalHold(w.artifactCatalog)
	}
	if leaseBudgets != nil {
		// §15.1: expose DELETE …/extension-denial backed by the same
		// leasecontrol budget source the in-process dispatch reads. The
		// route resolves the root row through the session store wired
		// above, which confines a tenant-admin to its own tenant.
		adminRouter = adminRouter.WithLeaseDenials(admin.SeamLeaseDenials{Delegation: platformtools.DelegationAdmin{Denials: leaseBudgets}})
	}
	// §5.2: surface live poolCondition / idlePodCount on the
	// admin pool GET when the gateway has a Kubernetes client (an
	// agent-namespace deployment). The minimal Postgres-only posture
	// leaves the reader unwired and the fields are omitted.
	if w.podBinder != nil && w.podBinder.Client != nil {
		lookup := poolstatus.Lookup{
			Reader:    w.podBinder.Client,
			Namespace: w.podBinder.Namespace,
		}
		adminRouter = adminRouter.WithPoolStatusReader(lookup)
		// spec: §17.8.2 step 3 — surface the cold-start bootstrapStatus
		// hoursOfData / estimatedConvergenceAt from the PodSet
		// CRD status the PoolScalingController writes.
		adminRouter = adminRouter.WithPoolBootstrapStatusReader(lookup)
		// spec: §4.6.2 — populate crdGeneration /
		// lastReconciledAt / lagSeconds / inSync on the sync-status
		// endpoint from the PodSet annotations the
		// PoolScalingController stamps. Only available with a cluster
		// client; the Postgres-only posture leaves the reader unwired and
		// the sync-status handler reports the Postgres-only generation.
		adminRouter = adminRouter.WithCRDGenerationReader(lookup)
	}
	// spec: §17.2 — wire the dynamic floor provider so the admin
	// effective-mode resolution and below-floor guard observe a ConfigMap
	// floor change without re-wiring. Always wired (even when the startup
	// flag is empty) because the reconcile may raise the floor at runtime.
	adminRouter = adminRouter.WithElicitationFloorProvider(admin.SeamElicitationFloor(platformtools.DelegationAdmin{Floors: elicitationFloorProvider}))
	// §16.7 deployment-transition audit emitter: the post-upgrade hook
	// reconciles the rendered Helm deployment config against the persisted
	// baseline and emits the gateway.*/platform.*/deployment.* transition
	// events under the operator's identity. F-8.2.5, F-9.2.10, F-17.2.8.
	adminRouter = adminRouter.WithDeploymentConfig(deploymentConfig)
	// §13.3 "Platform-admin impersonation": the distinct cross-tenant admin
	// code path (not routed through /v1/oauth/token). The service is built
	// only when every collaborator is present, and is otherwise an untyped
	// nil that leaves the routes unregistered.
	// spec: §13.3; §16.7; §12.3. F-13.3.20.
	adminRouter = adminRouter.WithImpersonation(newImpersonationService(impersonationCollaborators{
		pool: w.pgPool, signer: w.jwtSigner, cache: revProp, audit: auditOpsStore, appender: auditValidator,
	}, impersonation.Config{
		PlatformTenantID: "platform",
		MaxDuration:      time.Hour,
		Issuer:           *bearerExpectedIssuer,
		Audience:         w.expectedAuds,
		Clock:            clockinject.Now,
		NewID:            func() string { var b [16]byte; _, _ = rand.Read(b[:]); return fmt.Sprintf("imp-%x", b[:]) },
	}))
	// §6.2 / §11.3: pin the admin runtime validator
	// to the same outer bound the finalizing-state watchdog enforces, so
	// the §15.1 POST/PUT /v1/admin/runtimes and POST /v1/admin/bootstrap
	// handlers reject a runtime whose setupPolicy.timeoutSeconds exceeds
	// gateway.maxFinalizingTimeoutSeconds.
	adminRouter = adminRouter.WithMaxFinalizingTimeoutSeconds(*maxFinalizingTimeoutSeconds)
	// spec: §11.7 — record whether audit.siem.endpoint is
	// configured so the admin compliance gate can reject regulated-profile
	// tenant create/update and environment creation with
	// COMPLIANCE_SIEM_REQUIRED when SIEM is absent. F-11.7.2.
	adminRouter = adminRouter.WithSIEMConfigured(*auditSIEMEndpoint != "")
	// spec: §11.7 — record whether pgaudit is fully
	// configured (audit.pgaudit.enabled true and a sinkEndpoint set) so
	// the admin compliance gate rejects regulated-profile tenant
	// create/update and environment creation with COMPLIANCE_PGAUDIT_REQUIRED
	// when it is not. F-11.7.10.
	adminRouter = adminRouter.WithPgauditConfigured(*auditPgauditEnabled && *auditPgauditSinkEndpoint != "")
	// §15.1 / §24.13: wire the
	// schema-migration management endpoints when a Postgres DSN is set
	// (the migrations the runner applies live in the same database).
	if *postgresDSN != "" {
		if mig, err := schemamigrate.New(*postgresDSN); err != nil {
			log.Printf("lenny-gateway: schema-migration manager disabled: %v", err)
		} else {
			adminRouter = adminRouter.WithMigrationManager(mig)
		}
	}
	// §15.1 / §24.2: API-backed `lenny-ctl preflight`. The
	// endpoint probes the gateway's own configured backends, so it is
	// registered only when at least one backend DSN is set. The probes
	// re-dial (the endpoint is POST because the dials are
	// side-effecting). F-24.2.2.
	preflightConfig := preflightinfra.Config{
		PostgresDSN:    *postgresDSN,
		RedisDSN:       *redisURL,
		MinIOEndpoint:  *minioEndpoint,
		MinIOAccessKey: *minioAccessKey,
		MinIOSecretKey: *minioSecretKey,
		MinIOBucket:    *minioBucket,
		MinIOUseSSL:    *minioUseSSL,
	}
	if preflightConfig.Configured() {
		probers := preflightinfra.RealProbers()
		adminRouter = adminRouter.WithPreflight(admin.InfraPreflightFunc(func(ctx context.Context) []preflight.CheckResult {
			return preflightinfra.Run(ctx, preflightConfig, probers)
		}))
	}
	adminRouter = wireAudit(adminRouter)
	// The audit-events chain walk verifies receipt signatures with the
	// trusted receipt keys, and
	// GET /v1/admin/audit-receipt-keys serves them to external verifiers.
	adminRouter = adminRouter.WithReceiptKeys(w.receiptKeys)
	// POST /v1/admin/upload-token-keys/rotate writes the next §7.1
	// upload-token key through the ring every replica reloads.
	if w.uploadKeyRing != nil {
		adminRouter = adminRouter.WithUploadTokenKeyRotator(w.uploadKeyRing)
	}
	// §25.9 audit-query observability series (query latency, broken /
	// post-outage-rechain counters, scatter-gather fan-out). F-25.9.13.
	adminRouter = adminRouter.WithAuditMetrics(gwMetrics)
	if auditPruner != nil {
		// §16.4 force-drop override surface. F-11.7.17.
		adminRouter = adminRouter.WithAuditPruner(auditPruner)
	}
	// §12.5: the erasure-completion → tenant-scoped GC sweep
	// trigger. The erasure runner is built here but the retention-GC
	// collector is constructed later, so the runner closes over this
	// indirection and the GC block below assigns the real sweep once the
	// collector exists. Nil during the startup window before the GC block
	// runs (no erasure job can complete that early).
	var immediateGCSweep func(ctx context.Context, tenantID string)
	// spec: §12.8 step 2 — the §4.9 semantic cache holds
	// per-user cached LLM query/response pairs, so a user erasure must
	// purge it. The cache is opt-in (--llm-semantic-cache); when enabled
	// the in-memory store is built here and the same instance is reused on
	// the §4.9 proxy hot path below, so the erasure orchestrator purges
	// the exact cache the proxy populates. Nil when the cache is off
	// (nothing to erase). F-12.2.16.
	if *llmSemanticCache {
		erasureSemanticCache = semanticcache.NewInMemory(nil, 0, 0, clockinject.Now)
	}
	// bindReleaseProp carries the §11.4 step-2 binding-release request to
	// peer replicas on CH-BINDRELEASE (§28.5.7) over Redis pub/sub so the
	// bindings of sessions held on other replicas are released too. It is
	// built once, before the erasure runner, so the one fan-out reaches the
	// erasure drain, the tenant-deletion drain, the admin router's tenant
	// suspension drain, and the §11.4 full_revoke step: each publishes on
	// the same propagator, and its single Run subscriber is launched
	// alongside the other revocation propagators. The pod terminator is
	// wired only with warm-pod placement (--agent-namespace); without a pod
	// registry userPods is nil and no drain publishes. F-11.4.3, F-12.8.43.
	var (
		bindReleaseProp *bindrelease.Propagator
		userPods        admin.UserPodTerminator
	)
	if w.podRegistry != nil {
		// spec: §11.4 step 2 — each binding is released through the
		// session server's terminal binding release body.
		fanOut := &bindReleaseFanOut{registry: w.podRegistry, releaser: sessionSrv}
		fanOut.prop = bindrelease.New(fanOut, w.securityBus, w.replica,
			bindrelease.WithErrorHandler(func(err error) {
				log.Printf("lenny-gateway: §11.4/§12.8: publish binding-release request: %v", err)
			}))
		bindReleaseProp = fanOut.prop
		userPods = admin.SeamUserPods{Revocations: sessionSrv.AdminSeam(fanOut)}
	}
	// §12.8 GDPR erasure: build the DeleteByUser orchestrator over the
	// wired stores and expose it behind the admin erasure endpoints.
	// Session-scoped stores (transcripts, artifacts) are erased per
	// session before the session-keyed user-scoped stores.
	{
		sessionScoped := w.buildSessionScopedErasers()
		userScoped := w.buildUserErasers(quotaCounter, quotaFailOpenAccum, credentialPools, erasureSemanticCache)

		erasureCfg := erasure.Config{
			// spec: §12.8 (Lifecycle fence and drain) — the user's session
			// rows from the primary plus every id reserved for the user.
			Sessions:      erasureSessionLister{sessions: w.sessions}.List,
			SessionScoped: sessionScoped,
			UserScoped:    userScoped,
		}
		// spec: §12.8 — fail closed if the wired erasure
		// stores violate the dependency order (a foreign-key child erased
		// after its parent would leave orphan rows or violate a constraint).
		if err := erasure.ValidateOrder(erasureCfg); err != nil {
			log.Fatalf("FATAL: §12.8 erasure store ordering invalid: %v", err)
		}
		erasureOrch := erasure.New(erasureCfg)
		erasureJobs := w.erasureJobs
		// spec: §12.8 (Lifecycle fence and drain) — the initiated phase
		// drains the user's sessions over the primary listing, then re-checks
		// legal holds through the same enumeration the erase and retry
		// handlers run.
		var artifactHolds admin.ArtifactHoldChecker
		if w.artifactCatalog != nil {
			artifactHolds = w.artifactCatalog
		}
		erasureTerm := admin.SessionTerminator{Store: w.sessions, Force: sessionSrv.AdminSeam(nil)}
		// The runner stamps completed_at from the injected clock, as the
		// periodic quota checkpoint stamps its pass start, so the chaos
		// clock offset reaches both sides of the completed-erasure check.
		erasureRunner := erasurejob.NewRunner(erasureJobs, erasureOrch, func() time.Time { return clockinject.Now().UTC() }).
			WithFailureObserver(gwMetrics.IncErasureJobFailed).
			// spec: §12.8 — the per-job duration histogram for
			// erasure-throughput / SLA monitoring.
			WithLifecycleMetrics(gwMetrics).
			WithMaxConcurrentJobs(*f.erasureMaxConcurrentJobs).
			WithSessionDrain(func(ctx context.Context, tenantID, userID string) error {
				_, err := admin.DrainSessions(ctx, w.sessions, erasureTerm, userPods, tenantID, userID)
				return err
			}).
			// The store deletions wait until no drained session of the user
			// has a terminal pipeline that may still write.
			WithPipelineGate(w.erasurePipelineGate()).
			WithHoldCheck(func(ctx context.Context, tenantID, userID string) ([]erasurejob.Hold, error) {
				held, err := admin.HeldResourcesForUser(ctx, w.sessions, artifactHolds, tenantID, userID)
				if err != nil {
					return nil, err
				}
				holds := make([]erasurejob.Hold, 0, len(held))
				for _, h := range held {
					holds = append(holds, erasurejob.Hold{ResourceType: h.ResourceType, ResourceID: h.ResourceID})
				}
				return holds, nil
			}).
			// spec: §12.8 / §12.9 — record the tier-specific SLA
			// deadline on each job (T4 Restricted 1h, otherwise 72h).
			WithDeadlineResolver(func(ctx context.Context, tenantID string) time.Duration {
				if t, err := w.tenants.Get(ctx, tenantID); err == nil && t.WorkspaceTier == tenantkms.WorkspaceTierT4 {
					return time.Hour
				}
				return 72 * time.Hour
			}).
			// §12.5: on completion, trigger an immediate
			// tenant-scoped GC sweep for a `gcPriority: high` tenant.
			WithCompletionHook(func(ctx context.Context, tenantID, _ string) {
				if immediateGCSweep != nil {
					immediateGCSweep(ctx, tenantID)
				}
			})
		// spec: §12.8 — re-run the MemoryStore
		// erasure preflight at the start of every job so a backend that
		// regressed after the startup check (e.g. a rolling upgrade of an
		// external vector DB) aborts the job as memory_store_preflight_failed
		// before any deletion, leaving processing_restricted set and
		// incrementing lenny_erasure_job_failed_total{failure_phase=
		// memory_store_preflight}. F-9.4.3 / F-12.2.10.
		if w.memories != nil {
			memstore := w.memories
			// The preflight seeds and erases one fixed probe identity, so two
			// runs at once see each other's probe rows and fail. The runner
			// runs up to --erasure-max-concurrent-jobs jobs at once, so the
			// preflight runs one at a time on this replica.
			var preflightMu sync.Mutex
			erasureRunner = erasureRunner.WithMemoryPreflight(func(ctx context.Context) error {
				preflightMu.Lock()
				defer preflightMu.Unlock()
				return memorystore.ValidateMemoryStoreErasure(ctx, memstore)
			})
		}
		// §12.8: billing events are append-only, so the erasure job
		// pseudonymizes them rather than deleting them. Both the in-memory
		// and the Postgres billing stores implement the pseudonymize/count
		// pair (the pg path rewrites under SET LOCAL lenny.erasure_mode), so
		// the BillingEraser is attached whenever the ledger satisfies the
		// erasure interface. The pseudonymize path operates on the durable
		// ledger directly, so it asserts against billingLedger, not the
		// failover pipeline.
		if be, ok := w.billingLedger.(erasurejob.BillingErasureStore); ok {
			billingEraser := erasurejob.NewBillingEraser(be, w.tenants)
			// §12.8: on Postgres, serialize the per-user pseudonymize
			// and the salt-rotation migration through the cross-replica
			// `erasure_salt_migration:{tenant_id}` advisory lock.
			if w.pgPool != nil {
				billingEraser = billingEraser.WithRotationLock(saltlockpg.New(w.pgPool))
			}
			erasureRunner = erasureRunner.WithBilling(billingEraser)
			// §12.8: platform-admin compromise-response salt rotation.
			adminRouter = adminRouter.WithErasureSaltRotation(billingEraser)
		}
		// spec: §12.8 — step-14 OCSF dead-letter PII redaction.
		// When the audit chain is Postgres-backed, scrub raw canonical PII out
		// of the user's dead-lettered audit_log rows in place under a
		// KMS-signed RedactionReceipt, then emit gdpr.erasure_deadletter_redacted
		// (the in-system erasure record) and gdpr.erasure_deadletter_downstream_notified
		// (the GDPR Art. 17(2) signal to OCSF sinks) per row. The payload
		// rewrite runs under SET LOCAL lenny.erasure_mode; migration 0165 grants
		// lenny_erasure UPDATE on the two payload columns, and the erasure-role
		// connection wiring is shared with the Phase-4 audit DeleteByTenant
		// under F-12.2.16. The in-memory audit chain has no dead_lettered rows,
		// so the redaction is wired only on the durable store.
		if auditOpsStore != nil && auditValidator != nil {
			// Each receipt is signed inside the KMS under
			// platform:audit-signing by the signer
			// buildReceiptSigning loaded, so every replica signs alike.
			redactionSvc := deadletterredaction.New(deadletterredaction.Config{
				Store:  auditOpsStore,
				Emit:   auditValidator,
				Signer: w.receiptSigner,
				// Re-derive the OCSF translation error class the row was
				// dead-lettered with, so the redacted payload preserves it for
				// pipeline-failure forensics (§12.8).
				Classify: func(row audit.Row) string {
					_, err := ocsf.Translate(ocsf.Input{
						ID:                 row.ID,
						Sequence:           row.Seq,
						TenantID:           row.TenantID,
						EventType:          row.EventType,
						EventSchemaVersion: row.EventSchemaVersion,
						CreatedAtUnixMs:    row.Timestamp.UTC().UnixMilli(),
						Payload:            row.Payload,
						PrevHash:           row.PrevHash,
						ChainIntegrity:     audit.ChainUnchecked,
					})
					var te *ocsf.TranslateError
					if errors.As(err, &te) {
						return string(te.Class)
					}
					return string(ocsf.ErrClassMappingMissing)
				},
			})
			erasureRunner = erasureRunner.WithDeadLetterRedaction(redactionSvc.RedactForUser)
		}
		// spec: §12.8 (Processing restriction during erasure (GDPR Article
		// 18)) — the completion receipt is appended through the audit
		// appender, whose error keeps the job in progress, before the job
		// completes and lifts the restriction. Without an appender no
		// receipt can be written, so jobs stay in progress rather than
		// lifting the restriction unreceipted.
		if auditAppender != nil {
			erasureRunner = erasureRunner.WithCompletionReceipt(erasureReceiptSink{appender: auditAppender}.WriteReceipt)
		}
		adminRouter = adminRouter.WithErasure(erasureRunner, erasureJobs)
		// spec: §12.8 (Erasure SLA enforcement) — the erasure-SLA gauges
		// (lenny_erasure_job_age_seconds, lenny_erasure_job_overdue_seconds,
		// lenny_erasure_jobs_active) let the §16.5 ErasureJobOverdue alert
		// detect a stalled job before its deadline breaches. The runner
		// cannot advance a job's age while blocked inside a slow
		// DeleteByUser, so a separate sampler reads the registry. The
		// default deadline is the §12.9 T3 72h bound, used for a job that
		// recorded no deadline of its own. startLeaderElectedSweeps runs the
		// sampler and the runner's Poll on the gateway-leader gate.
		erasureSampler := erasurejob.NewSampler(erasureJobs, gwMetrics, 72*time.Hour, clockinject.Now)
		// spec: §12.3 (Postgres HA Requirements) — the Postgres job store's
		// all-tenants reads each record a cross_tenant_read event. The
		// Memory store reads under no sentinel, so nothing is wired there.
		if _, durable := erasureJobs.(*erasurepg.Store); durable && auditOpsStore != nil {
			ctr := erasureCrossTenantRead(auditOpsStore)
			erasureRunner = erasureRunner.WithCrossTenantReadAudit(ctr)
			erasureSampler = erasureSampler.WithCrossTenantReadAudit(ctr)
			adminRouter = adminRouter.WithErasureCrossTenantReadAudit(ctr)
		}
		w.erasureRunner = erasureRunner
		w.erasureSampler = erasureSampler
	}

	// §12.8 tenant-deletion lifecycle. The gateway hosts the background
	// reconciler that walks a tenant marked for deletion (state
	// `disabling`/`deleting`, set by DELETE /v1/admin/tenants/{id})
	// through the §12.8 phases: soft-disable, terminate sessions, revoke
	// credentials, Phase 3.5 legal-hold segregation (standard blocking
	// path), DeleteByTenant across the erasure-scope stores, Phase 4a KMS
	// destroy (operator-driven on a probe-only host), CRD cleanup, and the
	// erasure receipt. The persisted TenantState column is the durable
	// anchor; an in-memory Job is reconstructed from it each pass. The
	// runner ticks only while this replica is the gateway leader.
	// spec: §12.8. F-12.8.1, F-24.10.3.
	//
	// leaseRevoker is the §11.4 lease step. It returns each lease to its
	// pool through the credential assigner, which revokes the lease and
	// removes its record from the shared lease store, so every replica
	// rejects the lease's token. The step writes no deny-list entry (§11.4
	// step 1). Tenant-deletion Phase 3 runs it over every session of the
	// deleted tenant, and full_revoke runs it over the user's sessions.
	leaseRevoker := leaserevoke.New(w.llmLeases, w.credAssign, nil)
	{
		tenantErasers := w.buildTenantErasers(quotaCounter, quotaFailOpenAccum, credentialPools, erasureSemanticCache)
		deletionReconciler := &tenantdeletion.Reconciler{
			Jobs:     tenantdeletion.NewMemory(),
			Eraser:   &tenantEraser{erasers: tenantErasers},
			Disabler: tenantStateDisabler{tenants: w.tenants, clock: clockinject.Now},
			// §12.8 Phase 3: commit deleting, return the tenant's leases, and
			// delete its TokenStore rows through the Phase 4 tokens entry.
			// spec: §12.8 (Compliance Interfaces: Tenant deletion lifecycle Phase 3).
			Revoker: tenantCredentialRevoker{
				tenants:  w.tenants,
				sessions: w.sessions,
				leases:   leaseRevoker,
				tokens:   tenantEraserFunc(tenantErasers, "tokens"),
				clock:    clockinject.Now,
			},
			// §12.8 Phase 2: drain the tenant's sessions through the shared
			// lifecycle drain, each drain bounded by --lifecycle-tick-budget.
			// spec: §12.8 (Tenant deletion lifecycle), §12.8 (Lifecycle fence and drain).
			Terminator: w.newTenantSessionTerminator(
				admin.SessionTerminator{Store: w.sessions, Force: sessionSrv.AdminSeam(nil)},
				userPods,
				*lifecycleTickBudget,
			),
			Clock: clockinject.Now,
		}
		if auditAppender != nil {
			deletionReconciler.Receipts = auditReceiptSink{appender: auditAppender, clock: clockinject.Now}
			deletionReconciler.Blocked = tenantDeletionBlockedSink{appender: auditAppender, clock: clockinject.Now}
		}
		// §12.8 Phase 3.5 standard path: enumerate active tenant-scoped
		// legal holds (session + artifact) so the deletion pauses rather
		// than destroying held evidence.
		holdEnum := tenantHoldEnumerator{sessions: w.sessions}
		if w.artifactCatalog != nil {
			holdEnum.artifacts = w.artifactCatalog
		}
		deletionReconciler.LegalHolds = holdEnum

		// §12.8 Phase 3.5 override path: force-delete with
		// acknowledgeHoldOverride segregates held evidence into the
		// region-scoped escrow before deletion proceeds. An unconfigured
		// escrow (no --legal-hold-escrow-bucket) leaves the migrator
		// resolving every region as unresolvable, so the override fails
		// closed rather than destroying evidence. spec: §12.8.
		if auditAppender != nil {
			escrowCfg := escrowConfigFromFlags(*legalHoldEscrowBucket, *legalHoldEscrowEndpoint)
			// §12.8 sub-step 4 escrow record store: durable when Postgres is
			// wired (the records must survive the tenant tombstone so a hold
			// cleared after Phase 4 still resolves the escrow objects), else
			// in-memory. The migrator's escrowLedger writes records here and
			// the admin clear path's Releaser queries them.
			var escrowRecords legalholdescrow.RecordStore
			if w.pgPool != nil {
				escrowRecords = legalholdescrowpg.New(w.pgPool)
			} else {
				escrowRecords = legalholdescrow.NewMemRecordStore()
			}
			// §12.8 escrow store: one store over the configured escrow
			// bucket, separate from the artifact store so Phase 4's tenant
			// prefix delete never reaches the escrow copies. No bucket
			// builds no store, and the override fails closed.
			escrowBlobs, err := blobescrow.NewStore(context.Background(), objectStorageOptions(f),
				*legalHoldEscrowBucket, *legalHoldEscrowEndpoint)
			if err != nil {
				log.Fatalf("lenny-gateway: §12.8 %v", err)
			}
			escrowLed := escrowLedger{appender: auditAppender, records: escrowRecords, clock: clockinject.Now}
			deletionReconciler.Escrow = tenantEscrowMigrator{
				cfg:         escrowCfg,
				tenants:     w.tenants,
				artifacts:   w.artifactCatalog,
				blobs:       w.blobs,
				escrowBlobs: escrowBlobs,
				records:     escrowRecords,
				cipher:      escrowCipherFactory(w.kmsProvider),
				ledger:      escrowLed,
				metrics:     gwMetrics,
				appender:    auditAppender,
				clock:       clockinject.Now,
			}
			deletionReconciler.Override = escrowOverrideSink{
				appender: auditAppender,
				metrics:  gwMetrics,
				clock:    clockinject.Now,
			}
			// §12.8 escrow-GC release: clearing a hold (hold: false)
			// deletes the escrow objects it protected and emits
			// legal_hold.escrow_released.
			adminRouter = adminRouter.WithEscrowReleaser(&legalholdescrow.Releaser{
				Records: escrowRecords,
				Deleter: blobescrow.Deleter{Blobs: escrowBlobs},
				Ledger:  escrowLed,
				Clock:   clockinject.Now,
			})
		}

		// The receipt sink is required by the reconciler; without an audit
		// appender (a minimal no-audit posture) the lifecycle cannot write
		// its §12.8 Phase 6 proof, so the runner is only started when one
		// is wired.
		if deletionReconciler.Receipts != nil {
			w.tenantDeletion = &tenantDeletionRunner{
				reconciler: deletionReconciler,
				tenants:    w.tenants,
				clock:      clockinject.Now,
				interval:   *tenantDeletionInterval,
			}
			log.Printf("lenny-gateway: §12.8 tenant-deletion controller built (erasure stores: %d)", len(tenantErasers))
		}
	}
	if w.pgPool != nil {
		// §13.3 operator-initiated token revocation, durable in the
		// issued-token index and reflected in the revocation cache. The
		// admin endpoint routes through the propagator so a revocation
		// fans out to every replica's cache over Redis pub/sub, not just
		// the replica that served the request.
		adminRouter = adminRouter.WithIssuedTokens(issuedtokenstore.New(w.pgPool), admin.SeamRevocationCache{Tokens: adminops.TokenRevocations{Cache: revProp}})
	}
	// spec: §17.6 — the initial admin credential. Wired
	// when the gateway has both an in-cluster client (to write the
	// Secret) and a durable token store (so the minted token is
	// revocable on rotation). A deployment lacking either, or with
	// --admin-token-disabled, skips provisioning; the bootstrap response
	// then carries no adminToken section and the CLI prints no prompt.
	// F-17.6.3 / F-24.1.7.
	if !*adminTokenDisabled && w.clusterClient != nil && w.pgPool != nil && *adminTokenNamespace != "" {
		adminTokenProv, atErr := admintoken.New(admintoken.Config{
			Namespace:   *adminTokenNamespace,
			SecretName:  *adminTokenSecretName,
			AdminTenant: *adminTokenTenant,
			Issuer:      *bearerExpectedIssuer,
			Audience:    w.expectedAuds,
		}, w.jwtSigner, w.users,
			k8ssecret.New(w.clusterClient),
			adminIssuedTokens{store: issuedtokenstore.New(w.pgPool), cache: admin.SeamRevocationCache{Tokens: adminops.TokenRevocations{Cache: revProp}}, metrics: gwMetrics, clock: clockinject.Now},
			clockinject.Now)
		if atErr != nil {
			log.Fatalf("lenny-gateway: initial admin credential: %v", atErr)
		}
		adminRouter = adminRouter.WithAdminTokenProvisioner(adminTokenProv)
		log.Printf("lenny-gateway: initial admin credential active (Secret %s/%s, user %s)",
			*adminTokenNamespace, *adminTokenSecretName, adminTokenProv.Username())
	}
	// §11.4 full_revoke fan-out. Each dependency is independently
	// optional: the pod terminator is wired only with warm-pod placement
	// (--agent-namespace), the lease revoker only when the lease store
	// exposes per-session lookup, and the token revoker only with a
	// Postgres-backed issued-token index. A minimal gateway wires none
	// of them and still soft/hard disables a user. The pod terminator is
	// the binding-release fan-out built above the erasure runner.
	{
		var (
			userLeases admin.UserLeaseRevoker
			userTokens admin.UserTokenRevoker
		)
		// The §11.4 lease step built above, over the §4.9 credential-lease
		// store and the credential assigner.
		userLeases = admin.SeamUserLeaseRevoker{Revocations: adminops.UserLeases{Revoker: leaseRevoker}}
		if w.pgPool != nil {
			revoker := &userTokenRevoker{store: issuedtokenstore.New(w.pgPool).WithLimits(issuedtokenstore.Limits{
				RevocationTimeout: time.Duration(*w.f.tokenRevocationTimeoutMs) * time.Millisecond,
			})}
			// A nil *auditstore.Store must not reach the interface field:
			// a typed nil would pass the revoker's nil-emitter guard.
			if auditOpsStore != nil {
				revoker.reads = auditOpsStore
			}
			userTokens = revoker
		}
		adminRouter = adminRouter.WithUserRevocation(userPods, userLeases, userTokens)
	}
	// §4.9 emergency credential revocation lease terminator. Wired when
	// the lease store exposes per-credential lookup (both backends do);
	// it reuses the credential-lease revocation propagator so a revoked
	// pool credential is denied on every replica.
	if ls, ok := w.llmLeases.(poolLeaseStore); ok {
		adminRouter = adminRouter.WithPoolCredentialRevocation(
			admin.SeamPoolCredentialRevoker{Revocations: adminops.PoolCredentials{Revoker: &poolCredentialRevoker{leases: ls, denyList: credRenewalProp}}},
		)
		// §24.5 row 2: surface per-credential lease counts on the admin GET
		// from the same lease store the revoker drains.
		adminRouter = adminRouter.WithPoolCredentialHealth(
			&poolCredentialHealthReader{leases: ls},
		)
	}
	// §4.9.1 KMS-key-rotation re-encryption admin surface. Registered
	// only when at least one envelope-backed store is wired (Postgres).
	if credentialRekeyJob != nil {
		adminRouter = adminRouter.WithCredentialRekey(credentialRekeyJob)
	}
	// §4.9 Lenny-written credential Secret writer. Wired whenever the Token
	// Service link is present. A cluster config that cannot be resolved
	// yields a writer whose every operation fails with 503
	// SERVICE_UNAVAILABLE; 422 TOKEN_SERVICE_NOT_CONFIGURED applies only
	// when no Token Service is configured.
	if w.credentialSecretWriter != nil {
		adminRouter = adminRouter.WithCredentialSecretWriter(w.credentialSecretWriter)
	}
	// §4.9 admin-time RBAC live-probe on credential-pool writes. Wired
	// only when the Token Service link is present.
	if w.secretProber != nil {
		adminRouter = adminRouter.WithSecretAccessProber(w.secretProber)
	}
	adminRouter = adminRouter.WithPlatformInfo(
		admin.PlatformInfo{
			Version:       buildVersion,
			GitCommit:     buildCommit,
			BuildDate:     buildDate,
			OpsServiceURL: *opsServiceURL,
		},
		map[string]string{
			"gateway.addr":          *addr,
			"gateway.multiTenant":   boolStr(*multiTenant),
			"gateway.devMode":       boolStr(*devMode),
			"gateway.runtimeBin":    *runtimeBin,
			"gateway.postgres":      boolStr(*postgresDSN != ""),
			"gateway.redis":         boolStr(*redisURL != ""),
			"gateway.replicaId":     w.replica,
			"gateway.opsServiceURL": *opsServiceURL,
		},
	)
	// §11.2.1 operator-initiated billing-correction workflow. The
	// correction endpoints write through the failover billing pipeline.
	// Pending dual-control requests are held in the durable Postgres
	// registry when Postgres is wired, so a gateway restart does not lose
	// a pending request or its four-eyes audit trail (the spec rules out
	// restart-fragility for financial controls); the in-memory registry
	// backs the Postgres-less minimal gateway. F-11.2.11.
	var corrections correctionstore.Store = correctionstore.NewMemory()
	if w.pgPool != nil {
		corrections = correctionpg.New(w.pgPool)
	}
	adminRouter = adminRouter.WithBillingCorrections(
		w.billing, corrections, *billingDualControlThreshold,
	)
	// spec: §11.2.1 — wire billing.approverNotificationWebhook so
	// a dual-control correction entering the pending state notifies
	// eligible approvers. Nil leaves the channel unconfigured. F-11.2.14.
	if approverNotifier, err := buildApproverNotifier(*billingApproverWebhookURL, billingApproverWebhookSecret); err != nil {
		log.Fatalf("lenny-gateway: billing approver notification webhook: %v", err)
	} else if approverNotifier != nil {
		adminRouter = adminRouter.WithApproverNotifier(approverNotifier)
		log.Printf("lenny-gateway: §11.2.1 billing approver-notification webhook configured")
	}
	// spec: §24.6 / §15.1 — back `POST /v1/admin/quota/reconcile`
	// with the §11.2 MAX-rule reconcile over the Postgres token-usage
	// checkpoint. Until the checkpoint store is wired (no Redis/Postgres)
	// the route keeps answering 503 QUOTA_RECONCILE_UNAVAILABLE.
	// F-24.6.2 / F-24.6.3.
	if quotaCheckpointSvc != nil {
		adminRouter = adminRouter.WithQuotaReconciler(admin.QuotaCheckpointReconciler{Service: quotaCheckpointSvc})
	}
	// spec: §4.1 — record the constructed admin router and the admin-block
	// subsystems the §4.1 background-worker step reads onto the accumulator.
	// The §27 playground-revocation and §12.2 artifact-replication WithX
	// wiring that the mux and the background-worker step add later mutate
	// w.adminRouter in place.
	w.adminRouter = adminRouter
	w.kmsProbeLifecycle = kmsProbeLifecycle
	w.recommendationStore = recommendationStore
	w.bindReleaseProp = bindReleaseProp
	w.immediateGCSweep = immediateGCSweep
	return connectorAuthorizer, connectorInvoker, ruStore, erasureSemanticCache
}

// buildUserErasers returns the §12.8 user-scoped erasers in §12.8 rank
// order. Every ranked store the user path wires is listed by name; a store
// whose backend is absent in this posture is listed with a nil function,
// which the Orchestrator skips. The stores the user path does not wire are
// recorded in the erasure package's user exemptions, and ValidateOrder
// refuses a wiring that leaves a ranked store neither wired nor exempt.
//
// spec: §12.8 (Compliance Interfaces: DeleteByUser dependency-ordered
// deletion sequence, Storage backends in erasure scope).
func (w *gatewayWiring) buildUserErasers(
	quotaCounter *quotastore.Counter,
	quotaFailOpenAccum *quotafailopen.Accumulator,
	credentialPools credentialpoolstore.Store,
	semanticCache *semanticcache.InMemory,
) []erasure.Eraser {
	erasers := w.userCacheErasers(semanticCache)
	var quota erasure.DeleteByUserFunc
	// The whole §12.2 QuotaStore role: Redis counter, Postgres
	// token_usage_checkpoint, and the in-memory fail-open accumulator, so a
	// post-recovery reconcile cannot re-seed the erased user's usage.
	if quotaEraser := buildQuotaEraser(quotaCounter, w.pgPool, quotaFailOpenAccum); quotaEraser != nil {
		quota = quotaEraser.DeleteByUser
	}
	var audit, issued, pool erasure.DeleteByUserFunc
	// The step-13 audit no-op: the append-only chain has no user-scoped
	// deletion.
	if w.auditOpsStore != nil {
		audit = w.auditOpsStore.DeleteByUser
	}
	// TokenIssuanceStore: the user's issued-token rows past the §13.3
	// trailing hour.
	if w.pgPool != nil {
		issued = issuedtokenstore.New(w.pgPool).DeleteByUser
	}
	if credentialPools != nil {
		pool = credentialPools.DeleteByUser
	}
	// MemoryStore is a §12.1 pluggable role; FromStore compile-checks it
	// against StoreEraser. With the memory backend disabled
	// (--memory-enabled=false) w.memories is nil, and wrapping it would hand
	// the Orchestrator a non-nil closure over a nil interface, so the entry
	// stays listed by name with a nil function and the Orchestrator skips it.
	memory := erasure.Eraser{Name: "memory"}
	if w.memories != nil {
		memory = erasure.FromStore("memory", w.memories)
	}
	return append(
		erasers,
		erasure.Eraser{Name: "quota", DeleteByUser: quota},
		// Memory and the session-keyed interaction rows precede SessionStore.
		memory,
		erasure.FromCounting("interactions", w.interactions),
		erasure.Eraser{Name: "audit", DeleteByUser: audit},
		// The user's idempotency records, under every bound session.
		w.idempotencyUserEraser(),
		// SessionStore, the FK parent, after every child store.
		erasure.FromCounting("sessions", w.sessions),
		// TokenStore: connector refresh tokens, then registered user
		// credentials (§4.9 places them in TokenStore).
		erasure.Eraser{Name: "tokens", DeleteByUser: sumUserErasers(userDeleterFunc(w.connectorCreds), userDeleterFunc(w.credentials))},
		erasure.Eraser{Name: "issued_tokens", DeleteByUser: issued},
		erasure.Eraser{Name: "credential_pool", DeleteByUser: pool},
	)
}

// userCacheErasers returns the user-scoped entries for the coordination
// leases and the caches that precede QuotaStore.
func (w *gatewayWiring) userCacheErasers(semanticCache *semanticcache.InMemory) []erasure.Eraser {
	leases := erasure.Eraser{Name: "leases"}
	if w.erasureLeaseStore != nil {
		// Typed through FromCounting so the §12.1 erasure contract is
		// compile-checked at this wiring site.
		leases = erasure.FromCounting("leases", w.erasureLeaseStore)
	}
	semantic := erasure.Eraser{Name: "semantic_cache"}
	if semanticCache != nil {
		// The §4.9 SemanticCache is a §12.1 pluggable role; FromStore adapts
		// its error-only DeleteByUser.
		semantic = erasure.FromStore("semantic_cache", semanticCache)
	}
	sticky := erasure.Eraser{Name: "experiment_sticky"}
	if w.erasureSticky != nil {
		sticky.DeleteByUser = w.erasureSticky.DeleteByUser
	}
	// Purge staged billing events from the write-ahead buffer (Redis stream
	// and in-memory) before the erasure job's pseudonymizing phase, so a
	// post-erasure flush cannot re-insert the raw user_id.
	buffer := erasure.Eraser{Name: "billing_buffer"}
	if w.billingPipeline != nil {
		buffer.DeleteByUser = w.billingPipeline.PurgeStagedByUser
	}
	return []erasure.Eraser{leases, semantic, sticky, buffer}
}

// userDeleter is a store with a counting DeleteByUser.
type userDeleter interface {
	DeleteByUser(ctx context.Context, tenantID, userID string) (int, error)
}

// userDeleterFunc returns d's DeleteByUser, or nil when d is nil.
func userDeleterFunc(d userDeleter) erasure.DeleteByUserFunc {
	if d == nil {
		return nil
	}
	return d.DeleteByUser
}

// sumUserErasers runs each non-nil eraser in order, stops at the first
// error, and returns the summed count. It returns nil when every eraser is
// nil.
func sumUserErasers(fns ...erasure.DeleteByUserFunc) erasure.DeleteByUserFunc {
	var live []erasure.DeleteByUserFunc
	for _, fn := range fns {
		if fn != nil {
			live = append(live, fn)
		}
	}
	if len(live) == 0 {
		return nil
	}
	return func(ctx context.Context, tenantID, userID string) (int, error) {
		total := 0
		for _, fn := range live {
			n, err := fn(ctx, tenantID, userID)
			total += n
			if err != nil {
				return total, err
			}
		}
		return total, nil
	}
}

// buildSessionScopedErasers returns the §12.8 session-scoped erasers in rank
// order, which the orchestrator runs for each of the erased user's sessions
// before the user-scoped stores. A store whose backend is absent is listed
// with a nil function.
//
// spec: §12.8 (Compliance Interfaces: DeleteByUser dependency-ordered
// deletion sequence).
func (w *gatewayWiring) buildSessionScopedErasers() []erasure.SessionEraser {
	var mirror, artifacts, transcripts, queues, archive, evals, budget erasure.DeleteBySessionFunc
	// The §10.1.8 Postgres mirror of the step-1 coordination leases.
	if w.coordMirror != nil {
		mirror = sessionIDsAdapter(w.coordMirror.DeleteByUser)
	}
	if be, ok := w.blobs.(sessionArtifactDeleter); ok {
		artifacts = be.DeleteBySession
	}
	if te, ok := w.transcripts.(sessionArtifactDeleter); ok {
		transcripts = te.DeleteBySession
	}
	// §12.8 step 10: a podless suspended session's held messages can stay in
	// its Redis DLQ and durable inbox for up to the suspended-session
	// lifetime, so the erasure deletes both keys for each of the user's
	// sessions. session_dlq_archive is erased by ON DELETE CASCADE from
	// sessions and is exempt on this path.
	if w.messagingCoord != nil {
		queues = w.messagingCoord.EraseSession
	}
	// §12.8 step 11: session_tree_archive.root_session_id references
	// sessions(id) with no ON DELETE action, so it is erased per owned
	// session before SessionStore.
	if w.treeArchive != nil {
		archive = w.treeArchive.DeleteBySession
	}
	if w.evals != nil {
		evals = w.evals.DeleteBySession
	}
	budget = w.delegationBudgetSessionEraser()
	checkpoints := w.checkpointSessionErasers()
	return append([]erasure.SessionEraser{
		{Name: "coordination_mirror", DeleteBySession: mirror},
		{Name: "artifacts", DeleteBySession: artifacts},
	}, append(
		checkpoints,
		erasure.SessionEraser{Name: "transcripts", DeleteBySession: transcripts},
		erasure.SessionEraser{Name: "session_message_queues", DeleteBySession: queues},
		erasure.SessionEraser{Name: "session_tree_archive", DeleteBySession: archive},
		erasure.SessionEraser{Name: "eval_results", DeleteBySession: evals},
		erasure.SessionEraser{Name: "delegation_budget", DeleteBySession: budget},
	)...)
}

// rootRowDeleter deletes the delegation_tree_budget row of one root session
// within a tenant. *delegationbudgetpg.Store satisfies it.
type rootRowDeleter interface {
	DeleteByRoot(ctx context.Context, tenantID, rootSessionID string) (int, error)
}

// delegationBudgetSessionEraser returns the §12.8 step 16 eraser over the
// gateway's backends: the tree-wide Redis keys through the tree budget when
// Redis is configured, and the delegation_tree_budget row through Postgres
// when Postgres is configured. It is nil when neither backend is configured.
//
// spec: §12.8 (Compliance Interfaces: DeleteByUser dependency-ordered
// deletion sequence).
func (w *gatewayWiring) delegationBudgetSessionEraser() erasure.DeleteBySessionFunc {
	var keys rootPurger
	if w.treeBudgetConcrete != nil {
		keys = w.treeBudgetConcrete
	}
	var rows rootRowDeleter
	if w.pgPool != nil {
		rows = delegationbudgetpg.New(w.pgPool)
	}
	return delegationBudgetRootEraser(keys, rows)
}

// delegationBudgetRootEraser erases one session's delegation budget state
// before SessionStore deletion makes the root ids irrecoverable: it purges
// the tree-wide keys ({root_session_id}:dlg:*) and then deletes the root's
// delegation_tree_budget row under the tenant it receives, and fails the step
// on either error. A non-root session id owns neither, so both calls are
// no-ops for it. A nil keys or rows skips that backend; both nil returns nil
// so the orchestrator lists the store as absent.
//
// spec: §12.8 (Compliance Interfaces: DeleteByUser dependency-ordered
// deletion sequence).
func delegationBudgetRootEraser(keys rootPurger, rows rootRowDeleter) erasure.DeleteBySessionFunc {
	if keys == nil && rows == nil {
		return nil
	}
	return func(ctx context.Context, tenantID, sessionID string) (int, error) {
		total := 0
		if keys != nil {
			n, err := keys.PurgeRoot(ctx, sessionID)
			total += n
			if err != nil {
				return total, fmt.Errorf("purge delegation budget keys of %s: %w", sessionID, err)
			}
		}
		if rows != nil {
			n, err := rows.DeleteByRoot(ctx, tenantID, sessionID)
			total += n
			if err != nil {
				return total, fmt.Errorf("delete delegation budget row of %s: %w", sessionID, err)
			}
		}
		return total, nil
	}
}

// checkpointSessionErasers returns the session-scoped erasers for the
// checkpoint stores of the ArtifactStore family. Each store erases by a list
// of session identifiers, so the adapter erases one session at a time.
func (w *gatewayWiring) checkpointSessionErasers() []erasure.SessionEraser {
	var manifests, retention, meta erasure.DeleteBySessionFunc
	if w.partialManifests != nil {
		manifests = sessionIDsAdapter(w.partialManifests.DeleteByUser)
	}
	if w.checkpointRetention != nil {
		retention = sessionIDsAdapter(w.checkpointRetention.DeleteByUser)
	}
	if w.pgPool != nil {
		meta = sessionIDsAdapter(sessioncheckpointmetapg.New(w.pgPool, nil).DeleteByUser)
	}
	return []erasure.SessionEraser{
		{Name: "checkpoint_manifests", DeleteBySession: manifests},
		{Name: "checkpoint_retention", DeleteBySession: retention},
		{Name: "checkpoint_meta", DeleteBySession: meta},
	}
}

// sessionIDsAdapter adapts a store's DeleteByUser over a session-ID list,
// which ignores the user ID, to a per-session eraser. The store reports no
// count, so it records 0.
func sessionIDsAdapter(fn func(ctx context.Context, tenantID, userID string, sessionIDs []string) error) erasure.DeleteBySessionFunc {
	return func(ctx context.Context, tenantID, sessionID string) (int, error) {
		return 0, fn(ctx, tenantID, "", []string{sessionID})
	}
}

// buildHTTPSurface is an extracted §4.1 composition-root build step (R1).
// spec: §4.1 gateway subsystem seams.
// buildHTTPSurface composes the §15.1 REST mux: it mounts the session,
// admin, credential, playground, metrics, health, readiness, and
// drain-readiness handlers, wraps them in the §27.3 / §11 middleware stack
// (correlation, auth, rate-limit, idempotency, fail-open), and records the
// resulting *http.Server on w.httpSrv. The §13.4 stateless-routing wiring
// mutates w.mux in place later.
//
// spec: §4.1 gateway subsystem seams; §15.1 REST API; §27.3 middleware.

// erasurePipelineGate returns the §12.8 erasure runner's terminal pipeline
// gate: the identifiers of the user's sessions that are pipeline-pending or
// in their post-terminal window (admin.TerminalPipelinesPending), listed from
// the primary over w.sessions on the injected clock with the terminal
// pipeline budget buildStores computed, the one the session server's
// terminalContext applies, plus the pipeline wait margin. The gate returns
// identifiers rather than an admin error, because admin imports erasurejob.
// spec: §12.8 (Lifecycle fence and drain), §7.1 (Pipeline-pending session)
func (w *gatewayWiring) erasurePipelineGate() func(ctx context.Context, tenantID, userID string) ([]string, error) {
	return func(ctx context.Context, tenantID, userID string) ([]string, error) {
		return admin.TerminalPipelinesPending(ctx, w.sessions, tenantID, userID, clockinject.Now(), w.postTerminalCap, w.pipelineWaitMargin)
	}
}

// newTenantSessionTerminator returns the §12.8 Phase 2 session terminator
// over w.sessions, draining through term under the per-drain budget,
// publishing the drained sessions on pods (the binding-release fan-out, nil
// without a pod registry), and holding Phase 2 while a session is
// pipeline-pending or in its post-terminal window, with the terminal pipeline
// budget buildStores computed plus the pipeline wait margin, and the injected
// clock.
// spec: §12.8 (Tenant deletion lifecycle), §7.1 (Pipeline-pending session),
// §28.5.7 (Gateway-to-store)
func (w *gatewayWiring) newTenantSessionTerminator(term admin.DrainTerminator, pods admin.UserPodTerminator, budget time.Duration) tenantSessionTerminator {
	return tenantSessionTerminator{
		sessions: w.sessions,
		term:     term,
		pods:     pods,
		budget:   budget,
		cap:      w.postTerminalCap,
		margin:   w.pipelineWaitMargin,
		clock:    clockinject.Now,
	}
}
