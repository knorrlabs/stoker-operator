---
sidebar_position: 1
title: Introduction
description: What is Stoker and why it exists.
---

# Introduction

Stoker is a Kubernetes operator that continuously syncs Ignition SCADA gateway configuration from Git. Declare your desired gateway state (projects, themes, config files) in a Git repository, and Stoker keeps every gateway in sync automatically.

## The problem

Managing Ignition gateway configuration across multiple environments is manual and error-prone. Configuration changes made through the Designer get lost, drift between gateways goes unnoticed, and there's no audit trail of what changed or when. As gateway counts grow, this approach doesn't scale.

## How Stoker solves it

Stoker brings GitOps to Ignition. You commit configuration to a Git repository and create a `GatewaySync` custom resource that describes what to sync and where. Stoker's controller resolves the Git ref and discovers gateway pods by annotation. A mutating webhook injects an agent sidecar into each gateway pod when the pod is created. The agent clones the repo and delivers files to the gateway. When the agent finishes syncing, it calls the Ignition scan API so the gateway picks up changes without a restart.

Git becomes the source of truth. On every sync, Stoker overwrites edits made in the Designer or the gateway web UI to synced paths, and deletes files it synced earlier that are no longer in Git. Commit your changes to Git instead. See [orphan cleanup](./architecture.md#sync-agent) for what is deleted.

## Key features

- **Git-driven sync:** branch, tag, or commit SHA as the source of truth
- **Multi-gateway profiles:** one CR can serve many gateways using template variables (`{{.GatewayName}}`, `{{.Labels.site}}`)
- **Automatic sidecar injection:** a mutating webhook injects the sync agent with zero manual container config
- **Webhook-driven sync:** trigger instant syncs from GitHub releases, ArgoCD, Kargo, or any system that can POST JSON
- **Dry-run mode:** see how many files a sync would add, modify, or delete (in the status ConfigMap) without changing the live directory
- **Designer session awareness:** proceed, wait, or fail when Designer sessions are open (`designerSessionPolicy`)
- **No shared storage:** controller and agent communicate entirely via ConfigMaps

## How it works

```
┌─────────────┐     ┌──────────────┐     ┌──────────────────┐
│  Git Repo   │◄────│  Controller  │────►│  Metadata CM     │
│  (ls-remote)│     │  (reconcile) │     │  (ref, commit,   │
└─────────────┘     └──────┬───────┘     │   auth, mappings)│
                           │             └────────┬─────────┘
                    discovers                     │
                    gateways                      │ reads
                           │             ┌────────▼─────────┐
                    ┌──────▼───────┐     │   Agent Sidecar  │
                    │ Gateway Pods │◄────│   (clone, sync,  │
                    │ (annotated)  │     │    scan API)     │
                    └──────────────┘     └────────┬─────────┘
                                                  │ writes
                                         ┌────────▼─────────┐
                                         │   Status CM      │
                                         │   (sync result)  │
                                         └──────────────────┘
```

1. The **controller** watches `GatewaySync` CRs, resolves Git refs via `ls-remote` (no clone), and discovers gateway pods by annotation
2. A **mutating webhook** injects the agent as a native sidecar when annotated pods are created
3. The **agent** reads the metadata ConfigMap, clones the repo, syncs files to the gateway's data directory, and calls the Ignition scan API to reload

## Next steps

- [Concepts](./concepts.md): Kubernetes and Stoker terms used in these docs
- [Architecture](./architecture.md): deep dive into the controller, webhook, and agent
- [Quickstart](../quickstart.md): get a gateway syncing from Git in four steps
- [Installation](../installation.md): production install options
