# Contributing

Thanks for your interest in Stoker! This guide covers the local development workflow.

## Prerequisites

- Go 1.25+
- Docker (for image builds and functional tests)
- [kind](https://kind.sigs.k8s.io/) (for functional tests)
- kubectl
- Helm 3 (for chart testing)

## Setup

```bash
git clone https://github.com/knorrlabs/stoker-operator.git
cd stoker-operator
make setup    # configures git hooks
```

`make setup` points git to `.githooks/`, which includes a **pre-commit hook** that runs golangci-lint on staged Go files.

## Development Loop

```bash
make build    # build controller + agent binaries
make test     # unit tests (envtest)
make lint     # golangci-lint v2
make run      # run controller locally against your kubeconfig
```

### Running a Single Test

```bash
go test ./internal/controller/ -run TestControllers -v
go test ./internal/syncengine/ -run TestBuildPlan -v
```

Unit tests use **Ginkgo/Gomega with envtest** — a real API server is bootstrapped with CRDs. If running tests from an IDE, run `make setup-envtest` first to download the required binaries.

### E2E Tests

```bash
make e2e                                                       # full suite: setup kind + run tests
make e2e-test                                                  # run all Chainsaw tests (cluster must exist)
make e2e-test-focus TEST=controller-core/08-public-repo-no-auth  # single test
```

Tests use [Chainsaw](https://kyverno.github.io/chainsaw/) and run against a kind cluster with an in-cluster git server. Each test sets its own namespace, `spec.namespace: e2e-<test name>`, because the random names Chainsaw generates can collide between tests that run at the same time.

## Modifying CRD Types

After editing files in `api/v1alpha1/`:

```bash
make manifests    # regenerate CRDs, RBAC, webhook config
make generate     # regenerate DeepCopy methods
make helm-sync    # render CRD into Helm chart templates + verify RBAC parity
```

`make helm-sync` will fail if the RBAC rules in `config/rbac/role.yaml` have drifted from the Helm chart's `clusterrole.yaml`. Update both to keep them in sync.

## Code Style

- **Linter:** golangci-lint v2 (config in `.golangci.yml`). Key linters: `revive`, `staticcheck`, `govet`, `errcheck`, `misspell`.
- **Formatting:** `gofmt` and `goimports` are enforced by the linter.
- **Commit messages and PR titles:** [Conventional Commits](https://www.conventionalcommits.org/), `type(scope): subject` (e.g., `feat(chart): ship HA-friendly controller defaults`, `fix(deps): bump cel-go to v0.29.2`). The PR title sets the PR's label and its section in the release notes, through `.github/workflows/pr-labels.yml`.

## Pull Requests

- Keep PRs focused — one feature or fix per PR.
- Ensure `make lint` and `make test` pass before opening.
- New CRD fields need `make manifests && make generate && make helm-sync`.
- E2E test coverage (Chainsaw) is encouraged for end-to-end behavior changes.

The type and scope in the PR title set the label and the release notes section:

| Title | Label | Release notes section |
|-------|-------|-----------------------|
| any type with the `deps` scope, such as `fix(deps):` | `dependencies` | Dependencies |
| `feat` | `enhancement` | Features |
| `fix` | `bug` | Bug Fixes |
| `docs` | `documentation` | Documentation |
| `build`, `chore`, `ci`, `perf`, `refactor`, `revert`, `style`, `test` | `maintenance` | Maintenance |

- Renovate's `security` label puts a PR under Security, ahead of every row above.
- Any other title gets no label and lands under Other Changes.
- To move a PR to another section, retitle it. The workflow reruns on edit and swaps its label.
- Use the `deps` scope only for dependency updates.

## Project Layout

```
api/v1alpha1/          # CRD type definitions (GatewaySync)
cmd/controller/        # Controller binary entrypoint
cmd/agent/             # Agent binary entrypoint
internal/controller/   # GatewaySync reconciler
internal/agent/        # Agent orchestration (K8s-aware sync loop)
internal/syncengine/   # File sync engine (K8s-unaware, Ignition-unaware)
internal/ignition/     # Ignition gateway API client
internal/git/          # Git operations (ls-remote, clone/fetch)
internal/webhook/      # Pod injection webhook + webhook receiver
pkg/types/             # Shared annotations, labels, status types
pkg/conditions/        # Condition type/reason constants
config/                # Kustomize manifests (CRDs, RBAC, webhook, manager)
charts/stoker-operator/# Helm chart
test/e2e/              # Chainsaw e2e tests (kind-based)
```
