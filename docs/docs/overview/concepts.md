---
sidebar_position: 3
title: Concepts
description: Key Kubernetes and Stoker terms used throughout the docs.
---

# Concepts

Stoker is a Kubernetes operator for Ignition SCADA gateways. This page defines key Kubernetes and Stoker-specific terms used throughout the docs.

## Kubernetes concepts

| Term | What it means |
|------|--------------|
| **Cluster** | A set of machines (nodes) running Kubernetes. Think of it as the infrastructure that hosts your gateways. |
| **Namespace** | A logical partition within a cluster. Similar to folders; you might have `production` and `staging` namespaces for different environments. |
| **Pod** | The smallest deployable unit in Kubernetes. A pod runs one or more containers. Your Ignition gateway runs inside a pod. |
| **Sidecar** | An extra container that runs alongside your main container in the same pod. Stoker's sync agent runs as a sidecar next to the Ignition gateway container. |
| **Operator** | A program that watches for custom resources and takes action. Stoker's controller is an operator: it watches `GatewaySync` resources and manages sync behavior. |
| **Custom Resource (CR)** | An extension of the Kubernetes API. `GatewaySync` is a custom resource that you create to tell Stoker what to sync and how. |
| **CRD (Custom Resource Definition)** | The schema that defines a custom resource type. The `GatewaySync` CRD tells Kubernetes what fields are valid. |
| **ConfigMap** | A Kubernetes object that stores key-value configuration data. Stoker uses ConfigMaps to pass metadata from the controller to agents and to collect sync status. |
| **Annotation** | Key-value metadata attached to a Kubernetes object. Unlike labels, annotations cannot be used in selectors. Stoker uses annotations like `stoker.io/inject: "true"` to control which pods get the agent sidecar. |
| **Label** | A key-value pair used to select and filter objects. Stoker discovers gateway pods by the `stoker.io/cr-name` annotation, not by labels. The controller shows a gateway's `app.kubernetes.io/name` label as its name in `status.discoveredGateways` when the pod has no `stoker.io/gateway-name` annotation. |
| **Helm** | A package manager for Kubernetes. Stoker is installed via a Helm chart that templates all the Kubernetes resources. |
| **Mutating admission webhook** | A Kubernetes feature that intercepts object creation and modifies the object. Stoker's webhook injects the agent sidecar into gateway pods when they are created. |
| **RBAC (Role-Based Access Control)** | The Kubernetes permission system. The agent sidecar needs to read and write ConfigMaps, read its GatewaySync and its own pod, and create events in its namespace. By default the controller grants this automatically. |
| **kubectl** | The command-line tool for interacting with a Kubernetes cluster. Used throughout this guide to apply resources, inspect status, and view logs. |

## Stoker-specific terms

These terms are specific to Stoker and appear throughout the documentation.

| Term | What it means |
|------|--------------|
| **Ignition gateway** | The Ignition server process that runs in a pod and loads projects and configuration from its data directory. Stoker syncs files into that directory. |
| **Controller** | The Stoker component that runs as a Deployment, reconciles GatewaySync resources, resolves Git refs, and serves the injection webhook. |
| **Agent** | The Stoker sidecar in each gateway pod. It clones the repo, copies files into the gateway's data directory, and calls the Ignition scan API. |
| **GatewaySync** | The custom resource (CR) you create to define a sync. It specifies the Git repo, ref, authentication, gateway settings, and sync profiles. Short name: `gs`. |
| **Profile** | A named set of file mappings within a GatewaySync CR. Different gateways can use different profiles to get different subsets of the repo. Selected by the `stoker.io/profile` pod annotation; pods without it use the profile named `default`. |
| **Mapping** | A source-to-destination rule inside a profile. For example, `source: "projects/"` → `destination: "projects/"` copies the `projects/` directory from Git to the gateway's data directory. |
| **Managed destination** | A mapping's destination path. After each sync, the agent deletes files under it that an earlier sync wrote and that are no longer in Git. Files Ignition writes itself, such as `config/local/`, are never deleted. Paths that match `excludePatterns` or `**/.resources/**` are skipped, and paths outside managed destinations are never touched. See [orphan cleanup](./architecture.md#sync-agent). |
| **Template variable** | Placeholders like `{{.GatewayName}}`, `{{.PodOrdinal}}`, or `{{.Vars.key}}` in mapping paths and patch values. Resolved per-gateway at sync time so one profile can route different files to different gateways. Var keys must be valid identifiers (letters, digits, underscores; no dashes); the controller rejects other keys. A label key with dashes, dots, or slashes cannot be read with `{{.Labels.key}}`. `{{.GatewayName}}` is the pod's `stoker.io/gateway-name` annotation, or the pod name when the annotation is unset. |
| **Ref resolution** | The process of converting a branch name or tag to a specific Git commit SHA via `git ls-remote`. The controller does this without cloning the repo. |
| **Metadata ConfigMap** | `stoker-metadata-{crName}`: written by the controller, read by agents. Contains the resolved ref, commit, auth type, and profile mappings. |
| **Status ConfigMap** | `stoker-status-{crName}`: written by agents, read by the controller. Contains per-gateway sync results, error messages, and file change counts. |
| **Webhook receiver** | An HTTP endpoint (`POST /webhook/{namespace}/{crName}`) that accepts GitHub release events, ArgoCD and Kargo notifications, or a generic `{"ref": "..."}` JSON body. GitHub push events are not supported yet ([issue #309](https://github.com/knorrlabs/stoker-operator/issues/309)). Triggers an immediate sync instead of waiting for the poll interval. |
| **Native sidecar** | A Kubernetes feature, on by default from 1.29, where init containers can have `restartPolicy: Always`, making them run alongside the main container for the pod's lifetime. Stoker uses this for the agent. |

