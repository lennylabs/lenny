---
id: ERASE-I34
status: open
kind: question
severity: low
requirements: []
---

# Redis `WAIT` is unavailable on some managed cache services that §12.4 recommends

## Specification

§12.4 **Minimum topology:** "For cloud-managed deployments: use the provider's managed cache service (AWS ElastiCache, GCP Memorystore, Azure Cache for Redis) which provides equivalent HA, replication, and scaling".

## Evidence

- Found by the second review of the erasure redesign for budget data (EW-20). Candidate B of that redesign confirms its Redis deletions on the replicas with `WAIT`, and with `WAITAOF` where AOF is on.
- AWS, "Supported and restricted Valkey, Memcached, and Redis OSS commands" (https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/SupportedCommands.html, checked 2026-11-30): `wait` is among the commands that "are unavailable for serverless caches", and `waitaof` is not among the supported commands.
- GCP Memorystore and Azure Cache for Redis are unchecked.

## Gap

A design that relies on `WAIT` or `WAITAOF` for durability cannot run as written on ElastiCache Serverless, which §12.4 does not exclude. The specification does not state which Redis commands a managed service must accept.

## Suggested resolution

Whatever the owner decides on the erasure redesign's BE-10, check `WAIT` and `WAITAOF` on each managed service §12.4 names, and either state the command requirement in §12.4 and the deployment guide or give the design a path for services that refuse the commands.
