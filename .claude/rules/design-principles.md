# Design principles

Project-wide principles the owner has set for what Lenny contains and how the specification, the changes, and the documentation describe it. They apply to every change, every specification edit, and every documentation page, and to any agent that proposes a design. They complement `spec-driven-development.md`, which governs how a design reaches the specification, and `code-best-practices.md`, which governs the code.

## Top-level principle

Lenny's core stays small and generic. A design adds a protocol-neutral hook in Lenny before it adds machinery for a particular protocol, a vendor of what Lenny brokers, or a kind of runtime, and it documents everything an operator or a runtime author needs.

## Keep the core small

- When a feature integrates an external protocol or service, prefer leaving it outside Lenny's core: in an optional first-party repository, in an operator-run service reached through egress, or in a runtime. Lenny then adds only small, protocol-neutral hooks. The owner made the client API REST-only and moved the MCP, OpenAI, and A2A client adapters to their own repositories on 2026-11-14, and removed connectors on 2026-11-15.
- Before proposing a Lenny-side mechanism for an external protocol, check whether egress, a runtime, or an operator service already covers it, and present that option beside the Lenny-side one.
- Lenny carries no provider-specific or vendor-specific code for what it brokers on behalf of runtimes and clients: LLM providers, model hosts, VCS hosts, identity providers, and messaging channels. Wire formats Lenny must parse are allowed; vendor quirks belong to an operator-run gateway (owner's answer of 2026-11-19: "I don't want provider specific code in Lenny. Deployers can use LLM gateways for this.").
- Provider-specific code is allowed for the platform Lenny runs on and stores its own data in, such as object storage, KMS, managed Kubernetes distributions, and managed Postgres and Redis. Keep it contained where practical: in the provider's own package or file, without the provider's name in API fields, metrics, or error codes. Prefer a modular design in new code. Existing code is not rewritten only to meet this; it is refactored when a change already touches it for another reason (owner's answers of 2026-11-30: "This project is infrastructure and it should work with the different object storage providers we have been targeting." and "I don't want to needlessly re-write code … let's not make changes with a large blast radius just because of that right now").
- Lenny does not enforce policy by inspecting network traffic.

## Runtime-agnostic specification

- The specification defines no categories of runtime, such as coding, research, or chat, and keys no default or rule on one. A platform default applies to every runtime alike. A shipped reference runtime may describe its own defaults.
- Describe the isolation profiles factually. Choosing a profile is the operator's decision, so no text calls runc (the `standard` profile) development-only, test-only, or unfit for production. State what runc shares (the host kernel), what it does not protect against (a kernel exploit), and the controls that bound the risk (node separation and user namespaces).

## One region per deployment

- A Lenny deployment runs in one region, which a deployment-level setting names. Lenny keeps no per-region stores, endpoints, keys, or backup pipelines, and it routes no tenant, session, or write by region.
- Lenny checks that its workloads, its data, and its tenants are in the deployment's region. It refuses a tenant whose residency requirement names another region, and preflight confirms the region of the object store, Postgres, Redis, and KMS where the provider's API reports it, as the provider-code rule under "Keep the core small" allows.
- How a deployment uses the zones of its region is the deployer's choice: one zone or several, one deployment per zone, or Kubernetes in one zone with Postgres and Redis replicated across zones. The specification states only that a zone is not a region, that `dataResidencyRegion` names a region and never a zone, and that Lenny adds no zone setting and no per-tenant zone routing. Documentation describes zone layouts with their trade-offs, the cost of cross-zone traffic and the availability left after a zone failure.
- Disaster-recovery copies in another region are configured by the operator. While a tenant or environment declares a `dataResidencyRegion`, such a copy needs an acknowledgement with a justification, which is audited and shown in the posture of each residency tenant.
- Moving a tenant to another region is an export from one deployment and an import into another, outside Lenny.
- The design that carries this rule is [`changes/0194-single-region-deployments`](../../changes/0194-single-region-deployments/change.md), whose decisions 5 to 7 record the owner's answers of 2026-11-30 on disaster-recovery copies, zones, and tenant moves.

The owner's words, 2026-11-30: "I think we established that cross-region k8s clusters aren't really practical. So, realistically, one lenny deployment would live in a specific region. I don't think we need to worry about regions anymore (other than to make sure the data/workloads/tenant are running on the right region by maybe comparing a deployment's config value). This applies to everything in Lenny, not just data holds/escrows." On zones, the same day: "we shouldn't say a deployment always spans all AZs in a region".

## No compatibility machinery

Lenny has no deployments outside the project. A change adds no dual mode, legacy flag, or migration shim to preserve compatibility for an external user; it changes the interface and every caller. `code-best-practices.md` ("Configuration and compatibility") states the same rule for code.

## Document everything

Each change lists, under its documentation section, every detail an operator, a deployer, or a runtime author needs from it: settings and their defaults, node configuration, limits, failure modes, and contracts (owner's answer of 2026-11-13: "we must document all the relevant details of this design (and all others)"). A review treats a missing item as a defect.

## Where these principles apply

- Every change under `changes/`, every edit of `spec/`, and the documentation under `docs/`.
- Any proposal an agent makes to the owner.

## Maintenance

When the owner sets a lasting principle about what Lenny contains or how it is described, add it here with the date and the owner's words where they matter.
