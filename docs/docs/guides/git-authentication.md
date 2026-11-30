---
sidebar_position: 1
title: Git Authentication
description: Configure token, SSH, or GitHub App authentication for private repositories.
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# Git Authentication

Stoker supports three authentication methods for private Git repositories. Public repositories need no auth configuration: set `spec.git.repo` and `spec.git.ref`.

The controller reads the credential Secret to resolve the ref with `ls-remote`, and the agent sidecar uses a mounted copy to clone. Create every Secret in the same namespace as the GatewaySync.

<Tabs>
<TabItem value="token" label="Token" default>

## Token authentication

Use a personal access token (classic or fine-grained) for HTTPS repositories.

Stoker sends the token as the password with the fixed username `x-access-token`. GitHub accepts this. Before you rely on a token with another Git host, check that the host accepts an arbitrary username with a token.

1. Create a Secret containing the token:

   ```bash
   kubectl create secret generic git-token -n <namespace> \
     --from-literal=token=ghp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
   ```

2. Reference it in the GatewaySync CR:

   ```yaml
   apiVersion: stoker.io/v1alpha1
   kind: GatewaySync
   metadata:
     name: my-sync
     namespace: my-namespace
   spec:
     git:
       repo: "https://github.com/org/private-repo.git"
       ref: "main"
       auth:
         token:
           secretRef:
             name: git-token
             key: token
     # ... gateway, sync config
   ```

**When to use:** quick setup, CI-generated tokens, or when SSH is blocked by network policy.

:::tip Fine-grained tokens
GitHub fine-grained tokens let you scope access to a single repository with read-only permissions. Use them in production.
:::

</TabItem>
<TabItem value="ssh" label="SSH Key">

## SSH key authentication

Use an SSH key for repositories accessed through `git@` URLs.

1. Generate a deploy key:

   ```bash
   ssh-keygen -t ed25519 -f stoker-deploy-key -N "" -C "stoker"
   ```

   The key must not have a passphrase: Stoker cannot decrypt passphrase-protected keys. The `-N ""` flag creates an unencrypted key, so restrict who can read the Secret.

2. Add the public key (`stoker-deploy-key.pub`) as a read-only deploy key in your repository settings.

3. Create a Secret from the private key:

   ```bash
   kubectl create secret generic ssh-key -n <namespace> \
     --from-file=id_ed25519=stoker-deploy-key
   ```

4. Create a `known_hosts` Secret as described in [Verify the SSH host key](#verify-the-ssh-host-key-recommended).

5. Reference both Secrets in the GatewaySync CR:

   ```yaml
   apiVersion: stoker.io/v1alpha1
   kind: GatewaySync
   metadata:
     name: my-sync
     namespace: my-namespace
   spec:
     git:
       repo: "git@github.com:org/private-repo.git"
       ref: "main"
       auth:
         sshKey:
           secretRef:
             name: ssh-key
             key: id_ed25519
           knownHosts:
             secretRef:
               name: ssh-known-hosts
               key: known_hosts
     # ... gateway, sync config
   ```

**When to use:** organizations that prefer SSH-based access or need deploy keys scoped to individual repositories.

### Verify the SSH host key (recommended)

Without `knownHosts`, both the controller and the agent accept any host key. Anyone who can intercept traffic to your Git host can then serve your gateways arbitrary configuration. The controller reports this with the condition `SSHHostKeyVerification=False` (reason `HostKeyVerificationDisabled`). Always set `knownHosts` in production.

1. Fetch the host keys:

   ```bash
   ssh-keyscan -t ed25519,ecdsa,rsa github.com > known_hosts
   ```

2. Print the fingerprints and compare them with the ones your Git host publishes (for GitHub, the "GitHub's SSH key fingerprints" page in the GitHub docs):

   ```bash
   ssh-keygen -lf known_hosts
   ```

   `ssh-keyscan` does not authenticate the host. If you skip this comparison, you trust whatever server answered the scan.

3. Create the Secret:

   ```bash
   kubectl create secret generic ssh-known-hosts -n <namespace> \
     --from-file=known_hosts=known_hosts
   ```

4. Reference it under `spec.git.auth.sshKey.knownHosts`, as in the example above.

5. Confirm that verification is on:

   ```bash
   kubectl get gs my-sync -n <namespace> \
     -o jsonpath='{.status.conditions[?(@.type=="SSHHostKeyVerification")].status}'
   ```

   The command prints `True`. Both the controller and the agent now use strict host key checking, and they reject a connection when the server's key does not match the `known_hosts` data.

For a Git server on a non-standard port, the `known_hosts` entry must use the form `[git.example.com]:2222`.

:::tip GitHub Enterprise
For GitHub Enterprise Server, scan your enterprise host: `ssh-keyscan github.example.com > known_hosts`.
:::

</TabItem>
<TabItem value="github-app" label="GitHub App">

## GitHub App authentication

Use a GitHub App for fine-grained, organization-wide access without personal tokens.

### Setup

1. [Create a GitHub App](https://docs.github.com/en/apps/creating-github-apps) with **Contents: Read** permission.
2. Install the app on the repository (or organization).
3. Note the **App ID** from the app's settings page. The **Installation ID** is the number at the end of the installation's URL (`.../settings/installations/<installation-id>`).
4. Generate a private key and download the PEM file. Stoker accepts both PKCS#1 (`BEGIN RSA PRIVATE KEY`, the format GitHub downloads) and PKCS#8 RSA keys.
5. Create a Secret from the PEM key:

   ```bash
   kubectl create secret generic github-app-key -n <namespace> \
     --from-file=private-key.pem=your-app-key.pem
   ```

6. Reference it in the GatewaySync CR:

   ```yaml
   apiVersion: stoker.io/v1alpha1
   kind: GatewaySync
   metadata:
     name: my-sync
     namespace: my-namespace
   spec:
     git:
       repo: "https://github.com/org/private-repo.git"
       ref: "main"
       auth:
         githubApp:
           appId: 12345
           installationId: 67890
           privateKeySecretRef:
             name: github-app-key
             key: private-key.pem
           # apiBaseURL: "https://github.example.com/api/v3"  # GitHub Enterprise only
     # ... gateway, sync config
   ```

**How it works:** the controller exchanges the PEM private key for a short-lived installation access token (1-hour expiry) through the GitHub API. It caches the token per App and installation, and refreshes it 5 minutes before it expires, even when polling is disabled. The controller writes the token to a controller-managed Secret, `stoker-github-token-{crName}`, which the agent mounts at `/etc/stoker/git-token/token` to authenticate clone and fetch.

The PEM Secret stays in the GatewaySync's namespace and only the controller reads it. Agent pods never mount it, and the agent's RBAC grants no access to Secrets. Restrict `get` on Secrets in that namespace: anyone who can read the PEM can mint tokens for every repository the installation can reach.

**When to use:** organizations managing many repos, where individual tokens are impractical or against policy. App tokens rotate automatically and provide audit trails.

:::tip GitHub Enterprise Server
Set `apiBaseURL` to your GitHub Enterprise API endpoint (for example, `https://github.example.com/api/v3`). It defaults to `https://api.github.com` when omitted.
:::

</TabItem>
</Tabs>

## Verify authentication

Check the CR's conditions:

```bash
kubectl get gs my-sync -n <namespace> \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'
```

`RefResolved=True` means the controller authenticated and resolved the ref. If it is `False`, the message names the Secret, key, or remote error.

For GitHub App auth, also confirm that the controller created the token Secret:

```bash
kubectl get secret stoker-github-token-my-sync -n <namespace>
```

## Auth method comparison

| Method | Protocol | Scope | Rotation | Agent credential |
|--------|----------|-------|----------|-----------------|
| Token | HTTPS | Per-token | Manual | Mounted Secret |
| SSH key | SSH | Per-repo (deploy key) | Manual | Mounted Secret |
| GitHub App | HTTPS | Per-installation | Automatic (1hr) | Controller-managed Secret (PEM never mounted) |

## Next steps

- [GatewaySync CR Reference](../reference/gatewaysync-cr.md#specgitauth): full auth field reference
- [Multi-Gateway Profiles](./multi-gateway.md): route different gateways to different repo paths
