# Orion documentation

Orion is self-hosted monitoring, incident response and logs for personal projects and small teams.
This is the map of the documentation in this repository. The public documentation site lives in
[apps/website](../apps/website/).

## Start here

- [Getting started](getting-started.md): Core, a Server and your first alert in about ten minutes.
- [Set up Orion with an AI assistant](ai-setup.md): a runbook an AI agent follows to do the whole setup for you.
- [How Orion works](how-it-works.md): the pieces, the diagram and what it can watch.

## Run it

- [Deployment guide](deployment/README.md) and [first run checklist](deployment/first-run-checklist.md)
- [Core Docker deployment](deployment/core-docker.md)
- [Core environment variables](deployment/core-environment.md)
- [Upgrade notes: 0.6.0](deployment/upgrade-notes-0.6.0.md): alerting, Core self-monitoring and Resend email
- [Core security defaults](deployment/core-security-defaults.md)
- [Install and manage a Node](deployment/node-install-upgrade.md)
- [Server CLI cheat sheet](deployment/server-cli-cheatsheet.md)
- [SQLite backup and restore](sqlite-backup-restore.md)
- [Connect OpenTelemetry](opentelemetry.md): send logs, metrics and traces from any SDK or Collector, over HTTP or gRPC
- [Send logs from your apps](product-logs.md), [metrics](product-metrics.md) and [traces](product-traces.md), and [OTLP over gRPC](otlp-grpc.md)
- [Kubernetes position](deployment/kubernetes-position.md)

## Understand it

- [System design](system-design.md)
- [Architecture overview](architecture/system-overview.md) and the [architecture index](architecture/README.md)
- [Core features](architecture/core-features.md)
- [Data ingestion](architecture/data-ingestion.md)
- [Persistence and lifecycle](architecture/persistence-and-lifecycle.md)
- [Incident reconciliation](architecture/incident-reconciliation-flow.md)
- [Server monitors](architecture/node-monitors.md)

## Build and contribute

- [Local development](development/local-development.md)
- [Seed demo data](development/seed-demo-data.md)
- [Incident readiness PR checklist](development/incident-readiness-pr-checklist.md)
- [Release readiness gate](deployment/release-readiness.md)
- [Milestones](milestones/README.md)
