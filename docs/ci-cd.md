# CI / CD

What runs on every pull request and push to `main`, how the images reach Docker Hub, and what protects `main`. The same checks run locally through the scripts in [`development.md`](development.md#check-scripts).

## CI

Pushes and PRs to `main` run [`.github/workflows/ci.yaml`](../.github/workflows/ci.yaml). A new push to a PR cancels the run it replaces; runs on `main` are never cancelled.

| Job | What it checks |
| --- | --- |
| `versions` | `scripts/check-versions` |
| `backend-tests` | `go test -cover`, gosec |
| `backend-style` | gofmt, `go vet`, staticcheck |
| `backend-generated` | `scripts/ci-gen`: regenerated sqlc code and mocks must match the commit |
| `backend-vulns` | govulncheck on `backend-core` |
| `ml-tests` | pytest |
| `ml-style` | black, flake8 |
| `ml-audit` | pip-audit on `requirements.txt` and `requirements-dev.txt` |
| `frontend-tests` | Vitest |
| `frontend-style` | Prettier, ESLint, `tsc --noEmit` |
| `frontend-audit` | `npm audit` on `package-lock.json`, dev dependencies included; fails at high or critical |
| `secrets` | gitleaks over the full Git history |
| `config-lint` | hadolint on the three Dockerfiles (`.hadolint.yaml`), actionlint on the workflows, kubeconform on the rendered `k8s/base` and `k8s/overlays/local` plus `k8s/secrets.example.yaml` |
| `images` | Matrix over backend, ml, frontend. Builds the image with the CD build args (never pushed) and runs trivy; fails on HIGH or CRITICAL vulnerabilities that have a fixed version |

CI renders the Kubernetes manifests and validates them against the Kubernetes schemas but does not apply them, so their settings (`ENV: production`, `SEED_DEMO: "0"`, NetworkPolicies, `/metrics` kept off the HTTPRoute) are checked only by reading them. The Go tests pin what the API does with those values.

The setup steps read the Go, Node, and Python versions from `backend-core/go.mod`, `frontend/.nvmrc`, and `service-ml/.python-version`. Every action is pinned by commit SHA, with the release in a trailing comment. The workflow token is read-only (`contents: read`), and checkouts do not keep credentials.

Each scan job (`backend-vulns`, `ml-audit`, `frontend-audit`, `secrets`, `config-lint`, `images`) calls `scripts/ci-scan <check>`. That script holds the only copy of the scanner pins (images by digest, govulncheck and pip-audit by version), so a local run gives the CI result. `scripts/ci-scan` runs every check but the image scans, `scripts/ci-scan --images` adds them, and `scripts/ci-scan <check>` runs one. It needs Docker and, for most checks, the network, so `scripts/ci-all` does not call it.

[`.gitleaksignore`](../.gitleaksignore) lists fingerprints (commit, file, rule, line) of known findings in the Git history, each with its reason. A fingerprint matches one commit only, so the same secret committed again still fails the `secrets` job. An ignored finding is still in the history; ignoring it here does not make the value safe to keep using.

[`.github/dependabot.yml`](../.github/dependabot.yml) runs monthly with four update entries in two ecosystems: Docker base images in three directories, `backend-core`, `service-ml`, and `frontend` (one grouped PR per directory), and GitHub Actions (SHA and comment updated together). Go modules and npm and pip packages have no Dependabot entry; the audit jobs report their known vulnerabilities. Base images are pinned as tag@digest, and the runtime versions have one source each (`toolchain` line in `go.mod`, `.nvmrc`, `.python-version`), which `scripts/check-versions` enforces. Dependabot therefore ignores the updates that change a runtime line: Go and Python minor and major, Node major, and nginx minor and major (odd nginx minors are mainline; the repo tracks stable). Digest and patch updates still come, as do Node and Alpine minor updates. A Go, Node, or Python tag bump must change the version file in the same PR, or the `versions` job fails.

## CD

[`.github/workflows/cd.yaml`](../.github/workflows/cd.yaml) runs after CI completes, and its job runs only when that CI run succeeded and was triggered by a push to `main` of this repository (not a PR, not a fork). One publishing job runs at a time (job-level `concurrency`, so skipped runs never join the queue); a newer one waits, and if a third arrives meanwhile, the waiting one is cancelled and that commit gets no `<git-sha>` image until CD is re-run for it by hand. It calls `scripts/publish-image` for `DOCKER_USERNAME/remedylog-backend`, `DOCKER_USERNAME/remedylog-ml`, and `DOCKER_USERNAME/remedylog-frontend`, with these tags:

- `:<git-sha>`, the full commit SHA, for every commit. The script builds and pushes it when absent. A re-run of CD for the same commit reuses the pushed image and does not rebuild it.
- `:<VERSION>`, created once in the registry from the `<git-sha>` image, with the same digest and no rebuild. If the tag already exists at another digest, the script leaves it, prints a warning, and succeeds, so a commit that does not bump `VERSION` still publishes its `<git-sha>` image.
- No `latest` tag.

A registry lookup that fails for any reason other than "not found" (auth, network, rate limit) fails the run, so a transient error cannot move a version tag. The script cannot stop someone with push rights from overwriting a tag by hand. The three `przem4l/remedylog-*` repositories on Docker Hub have immutable tags enabled, which closes that gap; a fork that publishes its own images should enable the same.

`<VERSION>` is the SemVer in the root [`VERSION`](../VERSION) file (currently `1.0.0`). CD stops at the registry; it does not apply `k8s/` or roll the cluster. `k8s/base/kustomization.yaml` sets that same SemVer as the tag of all three images (`images:` `newTag: "1.0.0"`), and `scripts/check-versions` fails when it drifts from `VERSION`. Apply the manifests yourself after a push (see [`kubernetes.md`](kubernetes.md)). Required GitHub secrets: `DOCKER_USERNAME`, `DOCKER_PASSWORD`. [`CHANGELOG.md`](../CHANGELOG.md) lists what each version contains.

## Branch protection

A repository ruleset on `main` blocks direct pushes, force pushes, and deletion. Every change arrives through a pull request, and the 16 CI checks (the 13 jobs above plus the three `images` matrix entries) must pass before it merges. Branches do not have to be up to date with `main` first. No approving review is required. Repository admins may bypass the ruleset only when merging a pull request, never with a direct push.
