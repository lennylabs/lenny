---
layout: default
title: Core Concepts
parent: Getting Started
nav_order: 2
---

# Core Concepts

{: .no_toc }

This page introduces the vocabulary used throughout the rest of the docs. Each concept is covered in enough depth to answer "what is this, how does it work, and why is it designed this way?"

<details open markdown="block">
  <summary>Table of contents</summary>
  {: .text-delta }
- TOC
{:toc}
</details>

---

## Sessions

A **session** is the unit of work in Lenny. It represents a single interactive engagement between a client and an agent runtime running inside an isolated pod. Sessions are created, progress through a defined state machine, and eventually reach a terminal state.

### Session lifecycle

Every session progresses through a series of states. The state machine is strict: only specific transitions are allowed, and the gateway enforces them.

```mermaid
stateDiagram-v2
    [*] --> created: CreateSession
    created --> finalizing: FinalizeWorkspace
    finalizing --> ready: Workspace materialized
    ready --> starting: StartSession
    starting --> running: Agent runtime reaches ready
    running --> suspended: Interrupt or idle suspension
    running --> input_required: Agent calls request_input
    running --> completed: Agent finishes
    running --> failed: Non-retryable failure
    running --> cancelled: Client cancels
    running --> expired: Budget or deadline exhausted
    running --> resume_pending: Retryable failure (retries remain)
    running --> awaiting_client_action: Retryable failure (retries exhausted)
    input_required --> running: Input provided
    input_required --> cancelled: Parent cancels
    input_required --> expired: Deadline reached
    input_required --> resume_pending: Retryable failure (retries remain)
    input_required --> awaiting_client_action: Retryable failure (retries exhausted)
    input_required --> failed: Non-retryable failure
    input_required --> completed: Terminate
    suspended --> running: Message or resume (pod still held)
    suspended --> resume_pending: Message or resume (pod released)
    suspended --> completed: Terminate
    suspended --> cancelled: Client cancels
    suspended --> expired: Suspended-session lifetime or lease expiry
    suspended --> resume_pending: Retryable failure, pod still held (retries remain)
    suspended --> awaiting_client_action: Retryable failure, pod still held (retries exhausted)
    suspended --> failed: Non-retryable failure or budget keys expired
    resume_pending --> resuming: Pod allocated
    resume_pending --> awaiting_client_action: Resume window elapsed
    resuming --> running: Checkpoint restored
```

### What happens at each state

**created** -- The gateway has authenticated the client, evaluated policy, checked credential availability, claimed an idle warm pod from the pool, persisted the session record with the digest of the upload token the client generated, assigned credential leases, and returned a `session_id` to the client. The pod is reserved for this session. The client can now upload workspace files. If the session remains in `created` beyond `maxCreatedStateTimeoutSeconds` (default: 300s), it is automatically failed.

**finalizing** -- The client has called `FinalizeWorkspace`. The gateway instructs the pod's adapter to validate the staging area and atomically move files from the session's `/workspace/slots/{sessionId}/staging` to `/workspace/slots/{sessionId}/current`. Any [setup commands](#setup-commands) defined on the runtime (such as `npm ci` or `pip install`) then run, bounded by `setupPolicy.timeoutSeconds`. Workspace _content_ — files, archives, cloned repositories — is materialized from [workspace sources](#workspace-sources), not from setup commands.

**ready** -- Workspace materialization and setup commands have completed successfully.

**starting** -- The gateway has called `StartSession` on the adapter, and the runtime process becomes live for the session with the finalized workspace as its working directory. In the sidecar model, when the pod has launched no runtime process since its creation or since the platform last ended one, and the adapter has not marked the runtime not live, the runtime supervisor in the runtime container launches the runtime's configured `command` after the adapter writes the manifest, and the binary dials the adapter. A session that starts while a process is live reaches that process.

**running** -- The agent binary is active and processing messages. The client can send messages, and the agent produces streaming output. This is the main interactive state.

**input_required** -- A sub-state of `running`. The agent has called `lenny/request_input` to request clarification or additional information from its parent or the client. The pod is live, the runtime process is active, but the agent is blocked waiting for a response. The `maxClientIdleSeconds` idle clock is not evaluated during this state, because the runtime is waiting for a response; the separate `maxRequestInputWaitSeconds` timeout bounds the wait. All failure transitions that apply to `running` also apply to `input_required`.

**suspended** -- The session has been interrupted (by the client, by an interrupt signal, or by the agent itself), or it has been idle-suspended. After an interrupt, the pod is still held for a configurable duration (`maxSuspendedPodHoldSeconds`), allowing a fast resume without re-claiming a pod; when the hold elapses, the gateway checkpoints the workspace and releases the pod. Idle suspension happens when a `running` session has no activity for `maxClientIdleSeconds` (default: 900s) and the runtime adapter also observed none in that window; the gateway checkpoints the workspace and releases the pod or slot as it suspends the session. A session that cannot be idle-suspended, because its runtime is `type: mcp` or its pool runs `executionMode: service`, expires with the `max_idle_time` reason when `maxClientIdleSeconds` elapses instead. Any message, `resume_session` call, or `POST /v1/sessions/{id}/resume` resumes a suspended session; a session whose pod was released transitions through `resume_pending`. A suspended session does not count toward the concurrent-session limits, and it expires after `gateway.maxSuspendedSessionSeconds` (default: 7 days) in this state.

**resume_pending** -- The session needs to resume but does not currently have a pod. This happens after a retryable pod or runtime failure while retries remain, or when a message or resume call reaches a suspended session whose pod was released. The gateway's resume driver claims a new warm pod and restores the session onto it. While the warm pool or the session's credential pool is exhausted, the session waits in this state.

**resuming** -- A new pod has been claimed and the session is being restored from a checkpoint. The workspace snapshot is materialized on the new pod, and the `Resume` RPC restores the session from the checkpoint into the runtime process that the runtime supervisor launches on the new pod, as [Runtime Supervisor](../runtime-author-guide/lifecycle.md#runtime-supervisor) states.

**awaiting_client_action** -- Automatic recovery has stopped. Either the session's automatic retries were exhausted after a pod or runtime failure, or the resume window (`maxResumeWindowSeconds`) elapsed. The session is waiting for the client to take action (retry, cancel, or wait longer).

**completed** -- The agent has finished its work normally. The gateway then exports the final workspace to durable storage. When the export does not finish within `maxWorkspaceSealDurationSeconds`, the gateway records the session as `failed` with reason `workspace_seal_timeout`. This is a terminal state.

**failed** -- The session encountered an unrecoverable error: a non-retryable failure occurred, an internal error occurred, or all credential keys expired. This is a terminal state.

**cancelled** -- The client or a parent session explicitly cancelled the session. This is a terminal state.

**expired** -- A time-based limit was reached: the delegation lease's `perChildMaxAge`, a token budget, or a session deadline. This is a terminal state.

### Resume semantics

When a session is resumed (after pod failure or suspended pod release), the gateway:

1. Claims a new warm pod from the pool.
2. Assigns the session new credential leases on the new pod.
3. Materializes the workspace from the last successful checkpoint snapshot and restores the session from the checkpoint on the new pod via the `Resume` RPC, into the runtime process that the runtime supervisor launches on the new pod. A session that has neither a checkpoint nor a minimal eviction state record is rebuilt instead: the gateway materializes its workspace from the session's workspace plan, runs the plan's setup commands, and starts the runtime with no carried conversation state.
4. Emits a `session.resumed` event to the client with `resumeMode` (either `full` for a normal checkpoint restore, or `conversation_only` if only the minimal eviction state was preserved) and `workspaceLost` (boolean indicating whether workspace files were lost).
5. Increments `recovery_generation` on the session record. Clients can observe this counter to track how many times a session has been recovered.

The `recovery_generation` counter tracks pod recoveries. A separate `coordination_generation` counter fences stale gateway replicas. It advances when a different gateway replica takes over as session coordinator and each time a restore onto a replacement pod begins. A coordinator handoff does not increment `recovery_generation`, and neither counter decreases.

---

## Runtimes

A **runtime** defines a type of agent that can run on Lenny. It specifies the container image, execution mode, isolation profile, capabilities, and resource constraints for a class of agent sessions.

### Runtime-agnostic contract

Lenny is runtime-agnostic. Every agent meets the same contract, a documented interface that a binary in any language can implement. The contract has two sides:

- **The platform talks to the pod** over a private, authenticated internal protocol. This handles infrastructure plumbing: preparing the workspace, starting the session, taking checkpoints, delivering credentials, tearing down. The sidecar in each pod handles this side; your code never touches it.
- **The pod talks to your agent** through a stdin/stdout contract (one JSON object per line). At higher integration levels, it also opens a local tool server and a CH-RUNTIMEOPS, both of which are opt-in.

### Runtime types

**`type: agent`** -- The main runtime type. Participates in Lenny's full task lifecycle: receives messages via stdin, produces responses, can delegate to other agents, request human input via elicitation, access MCP tools, and manage multi-turn interactive sessions.

**`type: mcp`** -- Hosts an MCP server. Lenny manages the pod lifecycle (isolation, credentials, workspace, pool management, egress control, audit) but does not impose its own task lifecycle. The runtime binary is oblivious to Lenny: it runs an MCP server, and Lenny exposes it at a dedicated gateway endpoint (`/mcp/runtimes/{name}`). Useful for hosting tool servers, code interpreters, or specialized services that external clients connect to directly.

### Integration levels

Lenny defines three integration levels for `type: agent` runtimes. You can ship with the minimum amount of work and opt into more capabilities when you need them.

#### Basic

The floor: enough to get a custom runtime working with a small Lenny-specific protocol surface:

- **Protocol:** stdin/stdout, one JSON object per line.
- **Input:** reads `{type: "message"}` objects from stdin.
- **Sessions:** one long-lived process serves every session on the pod. A `{type: "session_start"}` frame opens each session and carries its own context, such as its credential file path, and a `{type: "session_end"}` frame releases it. A runtime that keeps no per-session context may ignore both.
- **Output:** writes `{type: "response"}` and `{type: "tool_call"}` objects to stdout.
- **Heartbeat:** must respond to each `{type: "heartbeat"}`, which the adapter sends for each session and which names that session in `sessionId`, with `{type: "heartbeat_ack"}` within 10 seconds. While the runtime does any work for the session, the acknowledgement carries the heartbeat's `sessionId` and `busy: true`, which keeps the session from idle suspension. The runtime SDKs do this while a message for the session is pending or being handled and while a busy hold (`HoldBusy` in Go, `hold_busy` in Python, `holdBusy` in TypeScript) is held. Work after a handler returns that takes no hold, including the rest of a streaming turn whose reply is not yet final, is not reported. Without a report, the adapter counts only the following traffic as activity for a session: each frame it writes to the runtime for the session other than `heartbeat` and `session_end`; each `message`, `tool_call`, `tool_result`, `response`, `set_tracing_context`, or `status` frame it reads from the runtime that names the session, or that carries no `sessionId` on a pod holding at most one [slot](../reference/glossary#slot); each CH-RUNTIMEOPS `llm_request_completed` that names the session; and each platform or connector MCP tool call for the session while it is in flight. When the gateway's idle clock (`maxClientIdleSeconds`, default 900s) fires for a session, the adapter seals the session only when it had none of that activity and no `busy` report in the window, and the gateway then idle-suspends the session and releases its pod or slot. If no acknowledgment is received, the adapter treats the runtime as hung for the session the heartbeat names: it ends the session's stream to the gateway when one is open and refuses each later stream for the session until the adapter releases the session, and the runtime process receives no signal. The gateway handles the session as a runtime crash under its retry policy.
- **Shutdown:** must handle `{type: "shutdown"}` by exiting within the specified `deadline_ms`.
- **Connection handshake:** when the runtime dials the message channel as a socket rather than reading stdin, it waits for the adapter manifest and sends the manifest's `mcpNonce` as its first line, `{"_lennyNonce": "..."}`. It answers a nonce-only `_lennyChallenge` that arrives before the first protocol frame, and reads the manifest again and redials when the adapter closes the connection before that frame. See the [Adapter Contract](../reference/adapter-contract.md#connection-handshake).
- **No MCP, no checkpointing, no lifecycle signals.**
- **Credential rotation:** if the credential needs to change mid-session, Lenny checkpoints the session and restarts it on a new pod. Basic-level runtimes that do not checkpoint lose the in-flight context.

#### Standard

Everything in Basic, plus a local connection to a tool server that the platform exposes:

- Reads the adapter manifest at `/run/lenny/adapter-manifest.json` to find the tool servers available in the pod.
- Connects to the **platform tool server** for delegation, discovery, streaming output parts, asking the user questions, and memory.
- Connects to **per-connector tool servers** for external tools (GitHub, Jira, and so on).
- Uses a standard MCP client library. There is nothing Lenny-specific beyond reading the manifest and presenting a nonce during the MCP `initialize` handshake.
- **Credential rotation:** same as Basic: checkpoint and restart.

**Note:** Standard and Full runtimes use abstract Unix sockets for the local tool connection, a Linux kernel feature. They are available wherever the adapter runs inside an in-cluster Linux pod. Under Embedded Mode (`lenny up`) the adapter runs in an in-cluster pod, which on macOS and Windows runs under Docker Desktop's Linux VM, so you can develop Standard and Full runtimes on any host. Only Source Mode (`make run`) runs the adapter on the host and so requires a Linux host for these levels; on macOS, run your runtime under `lenny up` or `docker compose up` instead.

#### Full

Everything in Standard, plus a CH-RUNTIMEOPS: a second local connection that carries operational signals:

- Opens a bidirectional JSON-lines stream over an abstract Unix socket (`@lenny-runtime-ops`), sending the manifest's nonce as the connection's first line.
- Answers each `session_start` with `session_started`. Each operational signal names its session by `sessionId`, and the [Adapter Contract](../reference/adapter-contract.md#ch-runtimeops-full-level-only) states how the signals are ordered against the acknowledgement.
- Supports cooperative checkpoints: the platform asks the runtime to quiesce, the runtime replies when it's at a safe point, the snapshot is captured, and the platform signals completion.
- Survives pod failures with consistent checkpoints.
- Handles interrupts cleanly via `interrupt_request` / `interrupt_acknowledged`.
- **Rotates credentials without restarting:** the platform sends `credentials_rotated`, the runtime rebinds its LLM provider in place, and replies `credentials_acknowledged`. The session keeps going.

### Runtime capabilities

Runtimes declare capabilities that affect platform behavior. `capabilities.interaction` specifies either `one_shot` (the runtime processes a single message and exits) or `multi_turn` (the runtime supports ongoing dialog), which determines how `lenny/request_input` works: one-shot runtimes cannot call it. Runtimes can also declare `capabilities.preConnect: true` to enable SDK-warm mode, where the agent process is pre-started in warm pods before any session is assigned (see SDK-warm pools under Pools).

### Execution modes

Each runtime is configured with an **execution mode** that determines how pods are used:

**`session`** -- A managed session is bound to a claimed pod for the session's lifetime. This is the default mode. Every session is bound to a [slot](../reference/glossary#slot) on every pod, whatever the pool's concurrency: each session gets its own workspace tree at `/workspace/slots/{sessionId}/current/` and its own credential lease. Session mode is parameterized by a `sessionPolicy` block that controls how the pod is shared across sessions:

- In the default configuration (`maxConcurrentSessions: 1`, `recycle.enabled: false`) each pod is exclusive to one session and terminates when the session ends. This prevents cross-session data leakage through residual workspace files, cached DNS, or runtime memory.
- With `recycle.enabled: true` the pod is reused across sequential sessions. A fresh credential lease is assigned per session, and a whole-pod scrub (`kill -9 -1` as the sandbox user, workspace directory removal, scratch cleanup, and `/tmp` flush) runs when occupancy reaches zero, unless the release ends the occupancy without reuse ([Recycle lifecycle](../reference/execution-modes#recycle-lifecycle)). Deployers must acknowledge the residual state risk with `recycle.acknowledgeBestEffortScrub: true`. When `recycle.maxSessionsPerPod` is above 1 and `recycle.scrubProfile` is not `vm-restart`, `recycle.runtimeProcess` selects whether the pod keeps its runtime process across sessions (`keep`) or ends it in each scrub so the next session runs in a newly launched process (`restart`). Under `keep`, `acknowledgeProcessLevelIsolation: true` is also required, because a later session can run in the process that served an earlier one; pool admission refuses the pool without it.
- With `maxConcurrentSessions > 1` the pod serves multiple sessions simultaneously. Those sessions share the pod's process namespace, `/tmp`, cgroup memory, and network stack, so isolation between them is process-level and filesystem-level only. Deployers must acknowledge process-level co-tenancy with `acknowledgeProcessLevelIsolation: true`.

**`service`** -- The gateway routes each message to any ready replica rather than binding a session to a pod. Pods serve successive requests with no scrub and share process space, network stack, `/tmp`, and page cache across same-tenant concurrent requests. Service mode provides no cross-message conversation continuity: every message is self-contained. Service-mode pools are pinned to a single tenant by the tenant-affinity routing layer. Useful for high-throughput stateless workloads. See [Execution Modes and Pod Lifecycle](../reference/execution-modes.md) for the full settings matrix.

### Derived runtimes

A **derived runtime** customizes an existing runtime (the **base**) without shipping its own container image. It is registered like any other runtime — via the admin API or `values.yaml` — but declares a `baseRuntime` reference and omits `image`. Because it reuses the base's image, creating a derived runtime is a configuration change, not a release: no new build, no new deployment, no new pool required. If no pool is registered for the derived runtime, the gateway serves it from the base runtime's pool; operators can attach a dedicated pool later if the variant earns its own warm capacity.

Derived runtimes exist so you can have per-team, per-environment, or per-purpose variations of the same agent binary without rebuilding anything. A single `claude-code` base runtime can have `claude-code-research` and `claude-code-legal` as derived variants, each with its own workspace defaults, delegation policy, and LLM credential pool.

A derived runtime can customize:

- **[`workspaceDefaults`](../runtime-author-guide/runtime-configuration.md#workspace-and-pool-defaults) and `setupCommands`** — appended to the base's (execution order: base → derived → client).
- **`setupPolicy.timeoutSeconds`** — the gateway uses the maximum of base and derived, so a derived runtime cannot shorten a base-defined safety margin.
- **`agentInterface`, `limits`, `supportedProviders`, `credentialCapabilities`, `labels`, `sessionPolicy`, `publishedMetadata`**.
- **`delegationPolicyRef`** — restrict-only; the derived policy must be a subset of the base's.
- **Pool configuration** — fully independent from the base, subject to the base's `allowedResourceClasses`.

Security-critical fields are inherited from the base and cannot be overridden: `type`, `executionMode`, `isolationProfile`, `capabilities.interaction`, `allowedResourceClasses`, and `integrationLevel`. A derived runtime can never weaken its base's isolation or execution guarantees. From a delegating parent's perspective the target name is opaque — it does not know (and does not need to know) whether the target is a standalone runtime or a derived one, so operators can split a runtime into variants without breaking existing delegation graphs.

---

## Pools

A **pool** is a group of pre-warmed pods that are ready to serve sessions for a specific runtime. Pools are the mechanism by which Lenny achieves low startup latency: pods are warm before requests arrive, so the only hot-path work is workspace materialization.

### Pre-warming strategy

Each pool maintains a configurable number of warm pods between `minWarm` and `maxWarm`. A warm pod is:

- Scheduled and running on a Kubernetes node.
- Using the selected `RuntimeClass` (runc, gVisor, or Kata).
- Runtime adapter listening and health-checked.
- Agent binary dependencies installed and loaded.
- Workspace directories present but empty.
- Marked "idle and claimable" via a readiness gate.
- **No** user session bound. **No** client files present. **No** LLM credentials assigned.

When a client creates a session, the gateway claims one of these idle pods from the pool. The pod transitions from `idle` to `claimed`, and workspace setup begins. Because the pod is already running, the client does not wait for container image pulls, runtime startup, or dependency installation.

### Pool-level configuration

Pools are configured with:

- **Runtime reference:** Which runtime definition this pool serves.
- **Resource class:** CPU, memory, and storage resource allocations (e.g., `small`, `medium`, `large`).
- **Isolation profile:** `runc` (standard container), `gvisor` (gVisor sandbox), or `microvm` (Kata Containers / Firecracker). Determines the `RuntimeClass` applied to pods.
- **Warm count range:** `minWarm` and `maxWarm` bounds for the number of idle pods.
- **Scaling policy:** Optional time-of-day schedules (e.g., scale to zero overnight), demand-based rules, and safety factors.
- **Egress profile:** Network policy applied to pods (`restricted`, `internet`, or custom).
- **Setup command policy:** The allowlist and limits that apply to the setup commands a client's workspace plan submits.

### SDK-warm pools

Runtimes that declare `capabilities.preConnect: true` can have their SDK process pre-connected during the warm phase. All pods in such a pool are **SDK-warm**: the agent process is started and waiting for its first prompt before any session is assigned. This removes SDK cold-start latency from the hot path.

If the incoming session's workspace includes files that must be present at SDK startup (configured via `sdkWarmBlockingPaths`, defaulting to `CLAUDE.md` and `.claude/*`), the gateway demotes the pod back to pod-warm state by tearing down and restarting the SDK process before proceeding with the normal workspace setup. A circuit breaker automatically disables SDK-warm mode for a pool if the demotion rate exceeds 90%.

### Scale-to-zero

Pools support `minWarm: 0` via time-of-day schedules:

```yaml
scalePolicy:
  scaleToZero:
    schedule: "0 22 * * *" # Scale to zero at 10 PM
    resumeAt: "0 6 * * *" # Resume warming at 6 AM
    timezone: "America/New_York"
```

Sessions arriving during zero-warm periods incur cold-start latency (a pod must be created from scratch). This is disabled by default for `type: mcp` pools to avoid latency spikes on tool server connections.

### Isolation Profiles

Each pool is assigned an **isolation profile** via Kubernetes `RuntimeClass`, determining the container runtime used for agent pods. Three profiles are available:

- **`sandboxed`** (gVisor) -- The default for all workloads. Provides userspace syscall interception, reducing the kernel attack surface.
- **`microvm`** (Kata Containers) -- For higher-risk or multi-tenant workloads requiring stronger isolation. Runs each pod inside a lightweight virtual machine.
- **`standard`** (runc) -- Standard OCI container runtime. Intended for development and testing only, and requires explicit opt-in. Not recommended for production multi-tenant deployments.

gVisor is the default; runc requires explicit opt-in. Delegation enforces isolation monotonicity: child sessions must use an isolation profile at least as strong as their parent. See SPEC Section 5.3.

---

## Gateway

The **gateway** is the only externally-facing component in Lenny. All client interaction enters and exits through gateway edge replicas. Pods are internal workers that are never directly exposed to clients.

### Why gateway-centric?

The gateway-centric design enforces the following properties:

- **Security boundary:** Clients never see pod addresses, internal endpoints, or raw credentials. The gateway authenticates, authorizes, and mediates every interaction.
- **Session portability:** Because session state is externalized (Postgres, Redis, MinIO), a client can land on any gateway replica. Pod failure triggers a resume on a different pod with no client-side routing changes.
- **Policy enforcement:** Rate limiting, token budgets, concurrency controls, content filtering, and audit logging all run in the gateway, not in the (untrusted) agent pod.
- **Protocol translation:** The gateway translates between external protocols (REST, MCP, OpenAI Completions, Open Responses) and Lenny's internal adapter protocol. Runtimes do not need to implement any external protocol.

### Stateless replicas

Gateway replicas are stateless; they can be scaled horizontally behind a load balancer with HPA. Sticky routing is an optimization (avoids re-reading session state from Postgres on every request) but is not a correctness requirement. Any replica can serve any session.

### Internal subsystems

The gateway binary is internally partitioned into four subsystem boundaries. These are Go interfaces within a single binary, not separate services, but they enforce isolation at the concurrency and failure-domain level:

**Stream Proxy** -- Handles MCP streaming, session attachment, event relay, and client reconnection. This is the subsystem that maintains the long-lived bidirectional connection between the client and the agent. Each stream has its own goroutine; a slow stream cannot block others.

**Upload Handler** -- Manages file upload proxying, payload validation, staging to the Artifact Store, and archive extraction. Upload processing is CPU- and I/O-intensive (decompression, virus scanning); isolating it prevents upload bursts from starving streaming connections.

**MCP Fabric** -- Orchestrates recursive delegation, maintains virtual child MCP interfaces, and manages elicitation chain forwarding. When an agent delegates to another agent, the MCP Fabric creates a virtual MCP server that the parent interacts with, while the actual child session runs in a separate pod.

**LLM Proxy** -- A credential-injecting reverse proxy for LLM provider traffic. For pools configured with `deliveryMode: proxy` (the default), the pod's LLM request passes through this subsystem, which validates the credential lease, injects the real API key, and forwards to the upstream provider -- so the pod never holds the actual API key. Pools configured with `deliveryMode: direct` bypass this subsystem: the materialized credential is delivered to the pod and the runtime calls the provider itself (see [Credentials](#credentials)).

Each subsystem has its own goroutine pool, concurrency limits, metrics, and circuit breaker. A saturated Upload Handler cannot consume goroutines needed by the Stream Proxy. If the LLM Proxy's upstream connections stall, the Stream Proxy and MCP Fabric continue serving normally.

---

## Delegation

**Recursive delegation** is implemented by the gateway. Any agent running on the platform can delegate work to other agents through the gateway. The gateway provides the operations; the agent binary decides whether and how to use them.

### How delegation works

When a parent agent wants to delegate work, it calls the `lenny/delegate_task` tool on the platform MCP server:

```
lenny/delegate_task(
  target: "code-review-agent",
  task: {
    input: [{ type: "text", text: "Review the auth module" }],
    workspaceFiles: {
      export: [{ glob: "src/auth/**", destPrefix: "/" }]
    }
  },
  lease_slice: {
    maxTokenBudget: 50000,
    maxChildrenTotal: 3,
    perChildMaxAge: 1800
  }
)
```

The delegation flow:

1. The parent agent calls `lenny/delegate_task` with a target runtime name, task specification, and optional budget slice.
2. The gateway validates the delegation against the parent's effective delegation policy and remaining budget (depth limits, fan-out limits, allowed runtimes, token budgets).
3. The gateway performs **cycle detection**: it checks the full runtime lineage from root to current node. If the target's `(runtime_name, pool_name)` tuple already appears in the lineage, the delegation is rejected with `DELEGATION_CYCLE_DETECTED` by default. Self-recursion (the same identity reappearing in lineage) can be opted in by runtimes. Even when self-recursion is admitted, `maxDepth` (Helm fallback `gateway.delegation.defaultMaxDepth`, default `10`) bounds the chain.
4. The gateway exports the requested files from the parent's workspace and stores them durably.
5. The gateway allocates a child pod from the target runtime's pool.
6. The exported files are streamed into the child pod, rebased to the child's workspace root.
7. The child starts with its own isolated workspace containing only the exported files.
8. The gateway creates a **virtual MCP child interface** and injects it into the parent.
9. The parent interacts with the child through this virtual interface (status, results, elicitation forwarding, cancellation).

### Scope narrowing

Delegation enforces strict scope narrowing. A child can never have more permissions, budget, or reach than its parent:

- **Token budgets** are sliced from the parent's remaining budget. A child cannot exceed what the parent allocated.
- **Delegation depth** is bounded by `maxDelegationDepth`. Each level of delegation decrements the remaining depth.
- **Fan-out** is controlled by `maxParallelChildren` (concurrent children) and `maxChildrenTotal` (lifetime children).
- **Tree size** is bounded by `maxTreeSize`, which caps the total number of pods in the delegation tree.
- **Allowed runtimes** are filtered by the delegation policy: a child can only delegate to runtimes explicitly permitted by policy.

### Lineage tracking

Every delegation creates a node in a **task tree**. The gateway tracks the full parent-child lineage, including session IDs, runtime identities, states, and pending results. Agents can query the tree via `lenny/get_task_tree` to understand the structure of their delegation hierarchy.

When a parent pod fails and resumes, the gateway reconstructs all active virtual child interfaces from the task tree stored in Postgres. The parent receives a `children_reattached` event with the current state of each child (running, completed, failed, `input_required`), along with any pending results or elicitations.

### Task trees

A delegation tree can grow to significant depth and breadth. The gateway manages memory carefully:

- Per-node in-memory footprint is approximately 12 KB (virtual child interface, event buffer, elicitation state, task metadata).
- A 50-node tree uses approximately 600 KB.
- `maxTreeMemoryBytes` (default: 2 MB) caps the aggregate in-memory footprint per tree.
- Completed subtrees are offloaded to Postgres and replaced with lightweight stubs, keeping memory bounded for long-running trees.

---

## Workspaces

A **workspace** is the pod-local filesystem area where an agent operates. Lenny follows a strict principle: **pod-local workspace, gateway-owned state**. The pod's disk is a cache; the authoritative session state lives in durable stores (Postgres, MinIO).

### Workspace lifecycle

**Uploading:** While the session is in `created`, a client can upload files and archives through the gateway. The gateway stores each upload and returns an `uploadRef` that identifies it. An upload is not yet part of the workspace and is not visible to the runtime.

**Materialization:** When the client calls `FinalizeWorkspace`, the gateway materializes the [workspace sources](#workspace-sources) of the session's workspace plan into `/workspace/slots/{sessionId}/current`. Upload content flows through the session's `/workspace/slots/{sessionId}/staging` for atomicity. Any [setup commands](#setup-commands) then execute. The workspace is now the runtime's working directory.

**Runtime operation:** The agent reads and writes files in `/workspace/slots/{sessionId}/current` during its session. All filesystem access is local to the pod; no shared NFS mounts, no distributed filesystem.

**Checkpointing:** The gateway periodically snapshots the workspace (tar of `/workspace/slots/{sessionId}/current`) and uploads it to the artifact store as a checkpoint. Runtimes integrated at the Full level participate in cooperative quiescence: the platform pauses the runtime at a safe point before the snapshot. At Basic and Standard levels the snapshot is taken without pausing, so it is best-effort.

**Sealing:** When the session completes, the workspace is exported to durable storage as a sealed, immutable snapshot. This snapshot is the session's final artifact and can be used to derive new sessions.

### Workspace sources

A workspace is populated from a declarative `sources[]` list in the `WorkspacePlan`. A session binds one workspace plan, either in the session creation request or, when creation carried none, in the body of the finalize request. A plan that names uploads binds at finalize, because the client uploads content after the session is created and receives the `uploadRef` of each upload in the upload response. A session created without a plan and finalized without one binds the empty plan.

The gateway materializes the bound plan's sources before the agent runtime starts: at finalize for a session created with `POST /v1/sessions`, and at start for a session created with `POST /v1/sessions/start` or served by a concurrent-workspace pool. The gateway materializes only the uploads that an `uploadFile` or `uploadArchive` source of the bound plan names. An upload that no source names stays out of the workspace. Lenny ships the following source types:

| Source          | Purpose                                                                                                            |
| --------------- | ------------------------------------------------------------------------------------------------------------------ |
| `inlineFile`    | Write a small file whose content is embedded directly in the request (e.g., `CLAUDE.md`, `.claude/settings.json`). |
| `uploadFile`    | Materialize a single file uploaded to the same session via `POST /v1/sessions/{id}/upload`, named by its `uploadRef`. |
| `uploadArchive` | Extract a `tar`, `tar.gz`, or `zip` archive uploaded to the same session via `POST /v1/sessions/{id}/upload-archive`, named by its `uploadRef`. |
| `mkdir`         | Create an empty directory (useful for output collection).                                                          |
| `gitClone`      | Clone a Git repository at a specified ref (branch, tag, or commit SHA).                                            |

`gitClone` is the canonical way to populate a workspace from a repository. The gateway performs the clone over its own network path — the pod itself has no network access during setup and never sees raw credentials. Lenny accepts HTTPS URLs only; authentication for private repositories is via credential-lease scopes (`vcs.github.read`, `vcs.github.write`), and the clone flow installs an in-pod HTTPS credential helper that fetches short-lived tokens from the gateway for follow-up `git pull` / `git push` operations. The gateway resolves `ref` to an immutable commit SHA when the plan binds, at session creation or at finalize, and persists it as `resolvedCommitSha`, so retries and resumes within the same session always materialize the same tree even if the branch moves.

```json
{
  "type": "gitClone",
  "url": "https://github.com/acme/app.git",
  "ref": "main",
  "depth": 1,
  "auth": { "mode": "credential-lease", "leaseScope": "vcs.github.read" }
}
```

For the full schema — including `depth`, `submodules`, per-provider auth, and error codes — see the [WorkspacePlan reference](../reference/workspace-plan.md).

### Setup commands

After sources are materialized, the runtime can run **setup commands** against the workspace — dependency installs, native compilation, permission fixups. They execute inside the pod, as the sandbox user, with `/workspace/slots/{sessionId}/current` as the working directory. Setup completes (or fails) before the agent binary starts.

The runtime's `setupCommandPolicy` checks the setup commands that a client's workspace plan submits. The setup commands from the runtime's own `workspaceDefaults` are exempt from the allowlist and from the command count. The following limits apply:

- **Prefix-matched allowlist.** `npm ci` permits `npm ci --no-audit` but not `npm install`.
- **Exec mode** (`shell: false`): commands run as an argv list, not `sh -c`, so shell metacharacters do not expand.
- **Bounded timeouts.** `workspacePlan.setupCommands[].timeoutSeconds` bounds a single command; `setupPolicy.timeoutSeconds` on the runtime caps the whole phase.
- **No ambient network.** Pods have no outbound network during setup by default. Commands that need the internet (for example, a package mirror) require a pool egress profile that explicitly allows it.
- **Non-root, read-only root filesystem.** Commands can write only to the workspace, `/tmp`, and session-scoped paths.

**Setup commands are not the right place to clone a repository.** Because the pod has no network by default and `git` would have to be separately allowlisted, repository content belongs in a [`gitClone` source](#workspace-sources), not in `setupCommands`. The split is deliberate: sources describe _what should be in the workspace_; setup commands describe _what to do once it's there_.

A typical runtime's setup policy:

```yaml
setupCommandPolicy:
  mode: allowlist
  shell: false
  allowlist: [npm ci, pip install, make, chmod]
  maxCommands: 10
setupPolicy:
  timeoutSeconds: 300
  onTimeout: fail
```

### Gateway-mediated file delivery

All session inputs and outputs enter and exit pods through the gateway. There are no shared volume mounts and no git-based workspace population. Checkpoint chunk objects are the one exception: the agent pod `PUT`s them to, and on resume and at a derived or replayed session's first bind `GET`s them from, object storage against a gateway-minted presigned capability (single key, single method, short expiry). The gateway remains the sole authority that resolves the key, validates the tenant prefix, and signs; the pod holds no object-store credential. This design enforces:

- **Least privilege:** Pods have no credentials to access the artifact store directly.
- **Tenant isolation:** The gateway validates tenant ownership on every file operation, including when it signs a checkpoint-chunk presigned capability against the session's `checkpoint_id` prefix.
- **Audit trail:** Every file upload and download is logged through the gateway.
- **Portability:** Workspace delivery works identically regardless of the underlying storage backend.

### Checkpointing and recovery

Checkpoints are the mechanism by which Lenny survives pod failures. A checkpoint is an atomic unit comprising:

- A workspace snapshot (tar of the session's `/workspace/slots/{sessionId}/current`).
- A session file snapshot (copy of the session's own `/sessions/{sessionId}` contents; a checkpoint captures no co-tenant's session files).
- Checkpoint metadata (generation, timestamp, pod state).

If either snapshot fails, the entire checkpoint is discarded; partial checkpoints are never stored. Periodic checkpoints run at a configurable interval (default: 600 seconds), with jitter to prevent thundering-herd storms across sessions.

When a pod fails, the gateway claims a new pod and restores the workspace from the last successful checkpoint. The `recovery_generation` counter is incremented so the client knows how many recoveries have occurred.

---

## MCP (Model Context Protocol)

Lenny uses MCP for client-facing interaction and agent-to-agent communication. It is not used for infrastructure plumbing between the gateway and the agent pod.

### Where MCP is used

| Boundary                          | Protocol                        | Why                                              |
| --------------------------------- | ------------------------------- | ------------------------------------------------ |
| Client to gateway                 | MCP (Streamable HTTP)           | Tasks, elicitation, auth discovery, tool surface |
| Adapter to runtime (intra-pod)    | MCP (local Unix socket servers) | Platform tools, per-connector tool servers       |
| Parent pod to child (via gateway) | MCP (virtual interface)         | Delegation, tasks, elicitation forwarding        |
| Gateway to external MCP tools     | MCP                             | Tool invocation, OAuth flows                     |
| Gateway to `type: mcp` runtimes   | MCP (dedicated endpoints)       | Direct MCP server access                         |

### Where MCP is not used

| Boundary                           | Protocol              | Why                                                                                                                                                                                                                                   |
| ---------------------------------- | --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Gateway to pod (lifecycle control) | Custom gRPC/HTTP+mTLS | Lifecycle operations (workspace setup, checkpointing, credential assignment, session start/stop) are infrastructure plumbing that does not map to MCP's task-oriented semantics. A custom protocol keeps the adapter contract simple. |

### Sessions and Tasks

A **session** is the only client-facing unit of execution, and each session has exactly one execution. "Task" is the name external protocols and the delegation API give to that unit: an MCP Task and an A2A Task are the protocol surface of a session, and `lenny/delegate_task` creates a child session. The mapping is 1:1; there is no separate task object below the session.

Lenny surfaces sessions as MCP Tasks to external clients. A Task represents a long-running operation with a defined state machine (submitted, working, input_required, completed, failed, cancelled). The gateway translates between Lenny's internal session state machine and the MCP Task state machine.

### Elicitation

MCP Elicitation is the mechanism by which agents request human input during a session. Elicitations flow hop-by-hop through the delegation chain:

```
External Tool → Gateway connector → Child pod → Parent pod → Gateway edge → Client/Human
```

The gateway mediates every hop and tags each elicitation with provenance metadata (originating pod, delegation depth, runtime type, purpose). Client UIs can distinguish between platform-initiated OAuth flows and agent-initiated prompts and apply appropriate trust indicators.

Elicitations have configurable timeouts, depth-based suppression rules, and budgets (`maxElicitationsPerSession`) to prevent agents from spamming users.

---

## Tenants

Lenny supports multi-tenancy; most deployments start as single-tenant.

### Multi-tenancy model

Every tenant-scoped record in the system carries a `tenant_id` column: sessions, tasks, tokens, memories, quota counters, credential pools, audit events, and more. The main isolation mechanism is **PostgreSQL Row-Level Security (RLS)**: every tenant-scoped table has an RLS policy that filters rows based on the database session's `app.current_tenant` setting. Every database call is wrapped in an explicit transaction that begins with `SET LOCAL app.current_tenant = '<tenant_id>'`.

This means that even if application-layer code has a bug and omits a `WHERE tenant_id = ?` clause, the database enforces isolation regardless. A missing WHERE clause cannot break tenant isolation.

### Single-tenant default

For single-tenant deployments, `tenant_id` defaults to a built-in value (`default`). The field is always present internally (RLS policies and queries always filter by it), but single-tenant deployers never need to set or think about it. The gateway automatically applies the default tenant.

Multi-tenant mode is enabled by configuring OIDC claims that carry tenant identity. No additional schema changes or migration is required.

### Platform-global vs tenant-scoped resources

Not all resources are tenant-scoped:

| Scoping model       | Resources                                                                                                                                     | Isolation mechanism                                                                                                                                                                                                                               |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Tenant-scoped**   | Sessions, tasks, tokens, memories, quota counters, credential pools, audit events, delegation policies, connectors, environments, experiments | `tenant_id` column + RLS                                                                                                                                                                                                                          |
| **Platform-global** | Runtimes, pools, external adapters                                                                                                            | No `tenant_id` column. Visibility controlled by access join tables (`runtime_tenant_access`, `pool_tenant_access`) with application-layer filtering. A single runtime or pool can be made available to multiple tenants without data duplication. |

### Namespace isolation

In Kubernetes, agent pods run in dedicated namespaces (`lenny-agents`, `lenny-agents-kata`) separate from the platform components (`lenny-system`). NetworkPolicies enforce a default-deny posture: pods cannot communicate with each other or with the internet unless explicitly allowed. The gateway is the only component allowed to initiate connections to agent pods.

---

## Credentials

Lenny manages two categories of credentials, both following a strict least-privilege model: pods never hold long-lived secrets.

### LLM provider credentials

When a runtime needs to call an LLM (Anthropic, AWS Bedrock, Vertex AI, Azure OpenAI, etc.), it does not hold the API key directly. Instead:

1. **Credential pools** are admin-managed, tenant-scoped sets of credentials for each provider. Deployers register API keys, IAM roles, or service accounts as pool entries.
2. At session creation, the gateway evaluates the `CredentialPolicy` and assigns a **credential lease**, a short-lived, revocable binding between the session and a specific credential from the pool.
3. The lease is delivered to the pod via the `AssignCredentials` RPC. Depending on the `deliveryMode`:
   - **Proxy mode (default):** The pod receives only a lease token. All LLM traffic flows through the gateway's LLM Proxy subsystem, which injects the real API key. The pod never sees the actual credential.
   - **Direct mode:** The pod receives the actual credential (short-lived STS token, access token, etc.) and calls the LLM provider directly. Used when proxy latency is unacceptable or when the provider requires direct client connections.
4. Leases have a TTL (provider-dependent, e.g., 1 hour for `anthropic_direct`, 15 minutes for `aws_bedrock`). The gateway handles automatic renewal.
5. When a credential fails (rate-limit, auth expiry, provider unavailable) or approaches its TTL, the gateway rotates the lease — see [Fallback and rotation](#fallback-and-rotation) below.

### Fallback and rotation

A credential can change during a session for two distinct reasons; Lenny handles them separately.

**Fallback rotation** — triggered by _failure_. When the runtime reports a rate-limit (HTTP 429), auth expiry, or upstream provider-unavailable error, the gateway:

1. Marks the current credential as degraded and starts its cooldown (`cooldownOnRateLimit`, default 60s — the credential is excluded from new assignments until cooldown elapses).
2. Walks the fallback chain for that provider, configured as `credentialPolicy.providerPools.{provider}.fallback.order`. The chain can include alternate credentials in the same pool, alternate pools (useful for cross-region failover), or a user-supplied credential if the session opted in.
3. Issues a replacement lease scoped to the failing provider only. Other providers used by the same session are untouched.
4. Increments the session's `rotationCount`. If `rotationCount` reaches `maxRotationsPerSession` (default: 3), the session terminates with `CREDENTIAL_FALLBACK_EXHAUSTED` instead of rotating indefinitely.

**Proactive renewal** — triggered by _TTL_. The gateway keeps a min-heap of active leases ordered by `renewBefore` and issues replacement leases before the current one expires. Proactive renewals do not consume the `maxRotationsPerSession` budget. If renewal itself fails (retries exhausted), the session falls through to the fallback path, which does consume the budget.

Both kinds of rotation deliver the new lease via the `RotateCredentials` RPC. What the runtime does with it depends on its [integration level](#integration-levels):

- **Full:** the adapter waits for any in-flight LLM request to drain (complete or error out), then sends a `credentials_rotated` message on the CH-RUNTIMEOPS. The runtime rebinds its provider in place, replies `credentials_acknowledged`, and the session continues without interruption. Subsequent LLM requests use the new credential.
- **Basic / Standard:** the session is checkpointed and restarted on a new pod. Basic runtimes that do not participate in checkpointing lose their in-flight context.

### Pool exhaustion

A pool can be exhausted at session creation, mid-session, or at a restore:

- **At session creation:** no eligible credential is available in the policy-selected pool (all at `maxConcurrentSessions`, all in cooldown, or none match the request's hints). The gateway returns `CREDENTIAL_POOL_EXHAUSTED`; clients retry after the pool drains.
- **Mid-session:** every credential in the fallback chain has been tried, or the session has already consumed `maxRotationsPerSession`. The session terminates with `CREDENTIAL_FALLBACK_EXHAUSTED`.
- **At restore:** a restore onto a replacement pod, after a pod failure or a resume of a suspended session whose pod was released, assigns the session new credential leases. While no eligible credential is available, the session waits in `resume_pending` until one frees or the resume window (`maxResumeWindowSeconds`) elapses.

Operators diagnose exhaustion via pool-status counters (`availableCount`, `leasedCount`, `coolingDownCount`, `disabledCount`) and the `lenny_credential_provider_rate_limit_total` / `lenny_gateway_credential_fallback_exhausted_total` metrics. The [credential-pool-exhaustion runbook](../runbooks/credential-pool-exhaustion.md) covers remediation — adding credentials, raising per-key concurrency, extending cooldown, or reducing session pressure.

### Connector credentials

When agents access external tools and agents (GitHub, Jira, Slack, etc.) via registered connectors, the OAuth tokens are managed by the **Token Service**, a separate process with its own KMS access. Pods never hold downstream OAuth tokens:

- Refresh tokens are stored encrypted at rest (envelope encryption via KMS).
- Access tokens are short-lived and cached in Redis (encrypted, not plaintext).
- The Token Service is the only component with KMS decrypt permissions.
- Gateway replicas request tokens via the Token Service API over mTLS. They receive short-lived access tokens, never refresh tokens or KMS keys.

### Credential leasing lifecycle

```mermaid
sequenceDiagram
    participant Client
    participant Gateway
    participant TokenService
    participant CredentialPool
    participant Pod

    Client->>Gateway: CreateSession(runtime)
    Gateway->>CredentialPool: Check availability
    CredentialPool-->>Gateway: Credentials available
    Gateway->>Gateway: Assign lease from pool
    Gateway->>Pod: AssignCredentials(lease)
    Pod->>Pod: Write credentials to /run/lenny/slots/{sessionId}/credentials.json
    Note over Pod: Runtime starts, uses credentials
    Pod->>Gateway: RATE_LIMITED event
    Gateway->>CredentialPool: Get alternate credential
    Gateway->>Pod: RotateCredentials(new lease)
    Note over Pod: Full: rebind in place
    Note over Pod: Basic/Standard: checkpoint + restart
    Client->>Gateway: Terminate
    Gateway->>CredentialPool: Release lease
```

The credential pool supports multiple assignment strategies:

- **`least-loaded`** (default): Assigns the credential with the fewest active sessions. Balances load across keys that share the same quota.
- **`round-robin`**: Rotates through credentials sequentially. Useful when each key has its own per-tier rate limit and you want even distribution.
- **`sticky-until-failure`**: Reuses the same credential for a given user until it is rate-limited or fails. Reduces churn for per-user rate-limit accounting and improves provider-side cache locality.

Each credential has a `maxConcurrentSessions` limit and a configurable `cooldownOnRateLimit` duration. When a credential hits a rate limit, it enters a cooldown period during which it is not assigned to new sessions.

### Credential routing

The `CredentialRouter` interface is the pluggable extension point that the gateway calls at session creation, when a session is restored onto a replacement pod, and at every rotation. The default implementation applies the pool's `assignmentStrategy` to the candidate credentials; custom implementations can consume `hints` (model, cost_tier, region) to route cost-aware, latency-based, or intent-based — for example, small models to a cheaper pool and large models to a premium pool, or EU traffic to EU-region credentials.

---

## Connectors

A **connector** is an external tool or agent registered via the admin API. Connectors are the mechanism by which agents running on Lenny access external services: both tool servers (GitHub, Jira, Slack) and external agents hosted outside the platform.

Connectors use MCP (Streamable HTTP) as the transport protocol. In the future, connectors will also support A2A (Agent-to-Agent) and Agent Protocol transports, allowing Lenny agents to delegate to external agents over their native protocols without requiring those agents to run on Lenny.

The gateway manages the full OAuth2 lifecycle for connectors: it handles authorization flows, stores refresh tokens encrypted via KMS (envelope encryption), and caches short-lived access tokens in Redis. Pods never see raw connector tokens; the gateway proxies all calls on behalf of the agent.

Connectors are scoped per tenant using Postgres RLS, and per delegation level via `DelegationPolicy`, which controls which connectors a child session is permitted to use. Delegated agents inherit only the external tool access their parent explicitly grants. See SPEC Section 9.3 for details.

---

## Environments

An **environment** is a named, RBAC-governed project context that groups runtimes and connectors for a team. Environments are tenant-scoped and provide transparent filtering: clients see only the runtimes and connectors available in their environment.

Environments support member roles for access control, runtime/connector selectors (label-based filtering) to control which platform resources are visible, and cross-environment delegation policies that govern whether sessions in one environment can delegate to runtimes in another.

Platform operators can partition a tenant's resources into logical project boundaries without duplicating runtime or connector definitions. See SPEC Section 10.6.

---

## Experimentation

Lenny provides **infrastructure primitives** for rolling runtime versions: pools of pod variants, deterministic request routing to a variant, and delivery of the chosen variant to the runtime in each session's `session_start` frame. These are the parts every experimentation flow needs and that are awkward to build anywhere else.

Lenny also ships a **basic built-in variant assigner**. `ExperimentDefinition` is an admin API resource with three lifecycle states (`active`, `paused`, `concluded`), and the `ExperimentRouter` uses deterministic HMAC-SHA256 bucketing with sticky assignment (per-user, per-session, or none) to route sessions to variant pools. Variant pools are sized automatically by the `PoolScalingController` proportional to traffic weight. This built-in path is intentionally limited — enough for simple runtime-version rollouts, not a replacement for a real experimentation platform.

For anything beyond simple rollouts, most teams plug in an **external experimentation platform** (LaunchDarkly, Statsig, Unleash, or any OpenFeature-compatible provider). Lenny integrates via OpenFeature and generic webhook targeting, so assignment decisions, targeting rules, rollout curves, and statistical analysis live where your team already runs them. See [OpenFeature integration](../operator-guide/openfeature-integration.md).

**Variant context delivery.** When a session is routed to a variant — by the built-in assigner or by an external platform — the gateway includes an `experimentContext` object (`experimentId`, `variantId`, `inherited`) in the session's `session_start` frame (see the [Adapter Contract](../reference/adapter-contract.md#inbound-messages-adapter-writes-to-your-stdin)). Runtimes use this to tag traces with variant metadata for filtering and grouping in their eval platform.

Delegation propagation modes (`inherit`, `control`, `independent`) control whether child sessions inherit, are forced to control, or are independently assigned variant groups. All variant-pool lifecycle transitions are operator-initiated or driven by the external platform; Lenny does not implement automatic winner declaration, statistical significance testing, or multi-armed bandits. See SPEC Section 10.7.

---

## Evaluation

**Lenny is not an eval platform.** Runtime builders choose whichever eval framework fits their workflow — LangSmith, Braintrust, Weights & Biases, Arize, Langfuse, or a home-grown pipeline — and Lenny stays out of the way. The gateway propagates `tracingContext` through delegation for cross-runtime trace stitching in those external platforms. When a session is routed to a variant, `experimentContext` is also available in the session's `session_start` frame; runtimes can use it to tag traces with variant metadata for filtering and grouping.

**Basic score storage (`/eval` endpoint).** For teams that want to persist scores alongside session state without standing up another system, Lenny exposes a basic mechanism to store and retrieve scores. It is a database table with an API in front of it — not an eval runner, not a judge, not a scoring model. Scorers submit scores via `POST /v1/sessions/{id}/eval` with multi-dimensional scoring: an aggregate `score` plus a `scores` breakdown (e.g., `{"coherence": 0.9, "relevance": 0.7, "safety": 1.0}`). When a session is routed to a variant, the gateway auto-populates `experiment_id` and `variant_id` on the stored record. The Results API (`GET /v1/admin/experiments/{name}/results`) provides per-variant aggregation over stored scores with mean, p50, p95, and per-dimension breakdowns. Session replay (`POST /v1/sessions/{id}/replay`) supports regression testing across runtime versions.

**Cross-delegation tracing.** Runtimes register tracing identifiers (run IDs, trace IDs) via `lenny/set_tracing_context` (MCP) or `set_tracing_context` (JSONL). The gateway propagates these identifiers to child delegation leases, supporting cross-runtime trace stitching in external eval platforms. This is an observability feature useful for any multi-agent delegation, not just experiments.

Lenny does not implement LLM-as-judge integration, scoring pipelines, eval scheduling, or outbound integrations with eval platforms; eval computation belongs in the framework the runtime chose. See SPEC Section 10.7.

---

## Memory Store

The pluggable `MemoryStore` interface provides persistent memory scoped by tenant, user, agent type, and session. The default implementation uses Postgres + pgvector with full RLS tenant isolation. Deployers can replace it with Mem0, Zep, or any vector database by implementing the interface.

Runtimes access the memory store via `lenny/memory_write` and `lenny/memory_query` platform MCP tools on the adapter's platform MCP server. Memories persist across sessions for the same user so the client does not have to re-supply prior context.

A `ValidateMemoryStoreIsolation` contract test verifies tenant isolation for custom implementations, and configurable retention controls (`maxMemoriesPerUser`, optional `retentionDays` TTL) keep storage bounded. See SPEC Section 9.4.

---

## Interceptors

The gateway's `RequestInterceptor` chain provides a 13-phase request hook system for custom logic at every stage of request processing, from pre-authentication through post-agent-output.

Built-in interceptors include `AuthEvaluator`, `QuotaEvaluator`, `DelegationPolicyEvaluator`, `ExperimentRouter`, `GuardrailsInterceptor` (disabled by default), and `RetryPolicyEvaluator`. External interceptors are invoked via gRPC (similar to Kubernetes admission webhooks) and can return `ALLOW`, `DENY`, or `MODIFY` decisions on content at any phase.

The `GuardrailsInterceptor` is compatible with AWS Bedrock Guardrails, Azure Content Safety, Lakera Guard, or custom classifiers. Deployers wire in their own content safety tools without modifying the gateway. See SPEC Section 4.8.
