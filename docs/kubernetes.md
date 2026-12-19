# Kubernetes

Deploying RemedyLog to a cluster: the manifests, a local kind cluster, a real cluster, secrets, upgrades, and Postgres backup. CD publishes images only and never touches a cluster (see [`ci-cd.md`](ci-cd.md#cd)).

Manifests live in [`k8s/`](../k8s/) as a Kustomize base plus overlays. You need a cluster with Gateway API (Envoy Gateway) and a CNI that enforces NetworkPolicies.

| Path | Contents |
| --- | --- |
| `k8s/base/` | Every manifest the app needs except the Secret. `kustomization.yaml` is the only place for the app image tag: its `images:` list sets `newTag` for `przem4l/remedylog-backend`, `-ml`, and `-frontend` to the SemVer in [`VERSION`](../VERSION); the manifests name the images without a tag. |
| `k8s/overlays/local/` | kind: images `remedylog-backend:local`, `remedylog-ml:local`, `remedylog-frontend:local` with `imagePullPolicy: Never` (backend, ml, frontend, and the `goose` container of the `db-migrate` Job; its `wait-for-db` init container pulls `postgres:15.18`), and `CORS_ORIGIN: "http://localhost:8088"`. |
| `k8s/secrets.example.yaml` | Template for Secret `remedylog-secrets`. Copy it to `k8s/secrets.yaml` (gitignored) and apply it on its own before the overlay; Kustomize does not include it. |

`scripts/check-versions` fails when a `newTag` in `k8s/base/kustomization.yaml` differs from `VERSION`, when a base entry also sets `digest:` or `newName:` (set the registry in your own overlay), when one of the three images has no entry or more than one, or when a manifest under `k8s/base` writes its own tag or digest for an app image. A release bumps `VERSION` and the three `newTag` values together.

The HTTPRoute sends `/api` to the backend Service and `/` to the frontend. Grafana, Prometheus, and Mailpit are Compose-only — see [Observability](usage.md#observability). `/metrics` and `/debug/pprof` stay cluster-internal.

## Local cluster (kind)

Tested on kind v0.33.0 (Kubernetes v1.37.0; kindnet enforces NetworkPolicy) with Envoy Gateway v1.10.1. The build, apply, and port-forward commands are the ones in the header comment of [`k8s/overlays/local/kustomization.yaml`](../k8s/overlays/local/kustomization.yaml).

```bash
go install sigs.k8s.io/kind@v0.33.0     # or the release binary
kind create cluster --name remedylog
kubectl apply --server-side -f https://github.com/envoyproxy/gateway/releases/download/v1.10.1/install.yaml
kubectl -n envoy-gateway-system wait --for=condition=Available deployment/envoy-gateway --timeout=5m

docker build -t remedylog-backend:local backend-core
docker build -t remedylog-ml:local service-ml
docker build -t remedylog-frontend:local frontend      # no VITE_API_URL: same origin behind the Gateway
kind load docker-image remedylog-backend:local remedylog-ml:local remedylog-frontend:local --name remedylog

cp k8s/secrets.example.yaml k8s/secrets.yaml   # edit; set BOOTSTRAP_ADMIN_* (no demo seed on the cluster)
kubectl apply -f k8s/base/namespace.yaml
kubectl apply -f k8s/secrets.yaml
kubectl apply -k k8s/overlays/local
kubectl -n remedylog wait --for=condition=complete job/db-migrate --timeout=10m
kubectl -n remedylog rollout status deployment/backend-deployment --timeout=10m

kubectl -n envoy-gateway-system port-forward service/$(kubectl -n envoy-gateway-system get service -l gateway.envoyproxy.io/owning-gateway-namespace=remedylog,gateway.envoyproxy.io/owning-gateway-name=remedylog-gateway -o jsonpath='{.items[0].metadata.name}') 8088:80
```

Then open **[http://localhost:8088](http://localhost:8088)** (the overlay's `CORS_ORIGIN`; no Compose service uses 8088).

- The overlay is applied in one go, `db-migrate` included. Its `wait-for-db` init container runs `pg_isready` until postgres answers, then `goose up` runs. Until the schema exists, a backend pod with `BOOTSTRAP_ADMIN_*` set exits at start (`relation "users" does not exist`) and kubelet restarts it with backoff; without those keys it starts and its API calls fail. Either way it converges once the Job completes, with no manual step (30–68 s on kind).
- Log in with the bootstrap admin. The first login requires a password change (**Update password** in the UI, `POST /api/users/change-password`).
- The Gateway is `Accepted` but not `Programmed` on kind: nothing assigns it a LoadBalancer address, so the way in is the port-forward to the Envoy Service.
- `kubectl port-forward` exits when the server answers 413 to an oversized upload before reading the whole body. Start it again.
- Without metrics-server (kind has none), `kubectl get hpa` shows `<unknown>` targets and the HPAs do not scale.
- After rebuilding an image under the same `:local` tag, load it again and run `kubectl -n remedylog rollout restart deployment/<name>`.

## Real cluster

Write your own overlay with `resources: [../../base]` and patch what differs: `CORS_ORIGIN` (the base value is a placeholder), `TRUSTED_PROXY_CIDRS`, and the registry (`newName` under `images:`) if you do not pull `przem4l/remedylog-*`. Leave the tag to the base `images:`: it is the `VERSION` that CD pushes. Apply in the same order as on kind: `k8s/base/namespace.yaml`, your `secrets.yaml`, then `kubectl apply -k` your overlay. The Gateway gets its address from the cloud LoadBalancer.

The GatewayClass references EnvoyProxy `remedylog-proxy` (`k8s/base/gateway.yaml`), which sets `externalTrafficPolicy: Local` on the Envoy Service that Envoy Gateway generates. Envoy then sees the real client address and puts it in `X-Forwarded-For`. The cost: a node with no Envoy pod drops LoadBalancer and NodePort traffic. Cloud load balancers skip such nodes through the Service's health-check node port; anything that targets a node port directly must pick nodes that run Envoy. `kubectl port-forward` goes to the pod and is not affected.

## Secrets and configuration

Edit `JWT_SECRET`, the Postgres password, `DATABASE_URL`, and the five `S3_*` keys (access and secret key must match the `seaweed-s3-config` ConfigMap in `k8s/base/seaweed.yaml`). Do **not** commit `k8s/secrets.yaml`. There is no demo seed on the cluster (`SEED_DEMO: "0"`).

- **Attachments.** The API keeps no files on the cluster: attachments go to in-cluster SeaweedFS (`k8s/base/seaweed.yaml`, S3 on port 8333) and there is no uploads PVC. All five `S3_*` keys are required; a missing one stops the backend pod at start (`CreateContainerConfigError`). An empty `S3_BUCKET` also stops it, because with `ENV: production` the API exits at startup with `S3_BUCKET must be set in production`. External S3 is the same secret with a different `S3_ENDPOINT` (and NetworkPolicy egress to that endpoint, not `app: seaweed`).
- **Client IP.** `TRUSTED_PROXY_CIDRS` in the ConfigMap (`10.244.0.0/16`, the kind pod network) names the Envoy Gateway pods whose `X-Forwarded-For` the API trusts for the client IP. Set it to the pod CIDR of your cluster, or every client shares one rate-limit bucket. Compose leaves it empty because the API is published directly.
- **Bootstrap admin.** If the database has no users, set both `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` (password rules are the same as in the API), apply the secret, restart the backend Deployment, log in, and **Update password**. Leave the keys blank to skip. The bootstrap and SMTP credential keys are optional references, so a `secrets.yaml` without them still starts the pod.
- **Mail.** Off by default. To send it, set `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, and `SMTP_FROM` in the ConfigMap (`k8s/base/configmap.yaml`, or a patch in your overlay), put relay credentials (if any) in the optional `SMTP_USERNAME` and `SMTP_PASSWORD` secret keys, and enable the commented SMTP example in `backend-egress` (`k8s/base/networkpolicy.yaml`) with the relay's address and port.

## Migrations and upgrades

Goose is a one-shot Job (`db-migrate`), not an initContainer on every backend replica. The Job deletes itself 10 minutes after it finishes; a later apply recreates it and `goose up` runs again (a no-op on a current schema). Job pod templates are immutable, so before applying a new image tag:

```bash
kubectl -n remedylog delete job db-migrate --ignore-not-found
kubectl apply -k k8s/overlays/local     # or your overlay
kubectl -n remedylog wait --for=condition=complete job/db-migrate --timeout=10m
```

The apply also sets the backend and ML Deployments back to their manifest `replicas: 2`, so one the HPA has scaled out drops to 2 pods until the HPA scales it up again (see [`architecture.md`](architecture.md#11-decisions-and-trade-offs)). The Job fails after 10 minutes in all (`activeDeadlineSeconds`), the same as the wait above, so `wait-for-db` does not loop forever on a database that never comes up. The new backend pods roll out while the Job migrates, so a migration must stay compatible with the previous release. Migration `023` is not: it renames `refresh_tokens.token` to `token_hash`, so old API pods break once it runs and new ones break before it. For that upgrade, delete `backend-hpa` and scale the backend Deployment to 0 first, so no old pod runs after the migration; the apply then restores the HPA and replicas, and login and refresh fail on the new pods until the Job completes. Rolling `023` back deletes every refresh token, which signs everyone out.

## Workload hardening

Every pod runs with `automountServiceAccountToken: false`, seccomp `RuntimeDefault`, a non-root user (SeaweedFS included), `allowPrivilegeEscalation: false`, all capabilities dropped, and a read-only root filesystem; writable paths are `emptyDir` volumes with a `sizeLimit`, the data claims, and the runtime's `/dev/shm` for Postgres shared memory (table in [`architecture.md`](architecture.md#32-kubernetes)). Backend, ML, and frontend sleep 5 s in `preStop`, so Envoy and kube-proxy drop the pod from their endpoints before it stops accepting connections. nginx writes its error log to stderr, so `kubectl logs` shows it. Jaeger keeps at most 20000 traces in memory (`MEMORY_MAX_TRACES`). SeaweedFS uses strategy `Recreate`, because its filer takes a file lock on the claim and a second pod fails at start.

## Postgres backup

Users, tickets, SLA, and VIP live on the `db` StatefulSet (`db-0`, PVC `db-data-db-0`). `k8s/secrets.yaml` is JWT, Postgres login, S3 keys, and optional bootstrap — it is **not** a data backup. Copying that file does not restore a deleted namespace. The SQL dump does not include attachments: they are in SeaweedFS (PVC `seaweed-data-pvc`), which nothing here backs up.

Take a copy straight from the running database pod (plain SQL on stdout; local socket, so no password on the command):

```bash
kubectl -n remedylog exec db-0 -- sh -c \
  'pg_dump -U "$POSTGRES_USER" -d remedylog --no-owner --clean --if-exists' \
  > remedylog.sql
```

CronJob `db-backup` (`0 2 * * *`; no `timeZone` is set, so 02:00 in the controller's time zone, UTC on most clusters) writes the same dump onto PVC `db-backup-pvc` and keeps the last seven files. `pg_dump` writes to a `.tmp` file that gets its `remedylog-*.sql` name only after it succeeds, so a failed run leaves no file and evicts no older dump. A finished Job is deleted after 24 hours. That volume is still in the cluster — copy a dump off it if the node dies. The Job pod exits when the dump is written, and `kubectl cp` cannot read from a completed pod, so mount the claim read-only in a short-lived reader pod and copy from that:

```bash
# optional: a fresh dump now
kubectl -n remedylog delete job db-backup-now --ignore-not-found
kubectl -n remedylog create job --from=cronjob/db-backup db-backup-now
kubectl -n remedylog wait --for=condition=complete job/db-backup-now --timeout=120s

kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Pod
metadata:
  name: backup-reader
  namespace: remedylog
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    runAsUser: 999
    runAsGroup: 999
    seccompProfile:
      type: RuntimeDefault
  containers:
    - name: reader
      image: postgres:15.18
      command: ["sleep", "3600"]
      securityContext:
        allowPrivilegeEscalation: false
        readOnlyRootFilesystem: true
        capabilities:
          drop: ["ALL"]
      volumeMounts:
        - name: backup
          mountPath: /backup
          readOnly: true
  volumes:
    - name: backup
      persistentVolumeClaim:
        claimName: db-backup-pvc
        readOnly: true
EOF
kubectl -n remedylog wait --for=condition=Ready pod/backup-reader --timeout=120s
FILE=$(kubectl -n remedylog exec backup-reader -- sh -c 'ls -1t /backup/remedylog-*.sql | head -1')
kubectl cp "remedylog/backup-reader:${FILE}" ./remedylog.sql
kubectl -n remedylog delete pod backup-reader
kubectl -n remedylog delete job db-backup-now --ignore-not-found

test -s remedylog.sql && tail -n 8 remedylog.sql | grep -x -- '-- PostgreSQL database dump complete'
```

Restore only a file for which that last command prints `-- PostgreSQL database dump complete`: an empty or cut-off file does not have it. (`pg_dump` 15.14 and later ends the file with a `\unrestrict` line after the marker, so the marker is not necessarily the final line.)

### Restore

Keep `remedylog.sql` off the cluster. To load it back onto the same StatefulSet, stop the API first (the HPA would otherwise bring the pods back). In the kind drills the API was down for 14–16 s:

```bash
kubectl -n remedylog delete hpa backend-hpa --ignore-not-found
kubectl -n remedylog scale deployment/backend-deployment --replicas=0
kubectl -n remedylog wait --for=delete pod -l app=backend --timeout=120s
kubectl -n remedylog exec -i db-0 -- sh -c 'psql -U "$POSTGRES_USER" -d remedylog -v ON_ERROR_STOP=1 --single-transaction' < remedylog.sql
kubectl apply -k k8s/overlays/local     # or your overlay; restores the HPA and replicas
kubectl -n remedylog rollout status deployment/backend-deployment --timeout=5m
```

- Do not apply the overlay between scaling to 0 and `psql`: it resets the replicas and recreates the HPA.
- Restoring over an existing schema works because the dump is made with `--clean --if-exists`. With `--single-transaction` and `ON_ERROR_STOP`, a failed statement leaves the database as it was.
- The apply also recreates `db-migrate` if its TTL has removed it. It starts after `psql` has finished, so `goose up` finds the restored schema and logs `no migrations to run`.
- This lab uses `pg_dump` / `psql`, not a PVC snapshot.

### Total loss of the database volume

Stop the API the same way, then re-create only the database from its base manifest (it carries its namespace, and `k8s/overlays/local` does not patch the StatefulSet). Applying the whole overlay here would also start the backend and, if its TTL has removed it, `db-migrate`, whose `goose up` would race `psql` on the empty database. In the kind drill (a 28 KB dump, `db-migrate` already removed by its TTL) the procedure took 25 s, the API down for about 20 s of it:

```bash
kubectl -n remedylog delete hpa backend-hpa --ignore-not-found
kubectl -n remedylog scale deployment/backend-deployment --replicas=0
kubectl -n remedylog wait --for=delete pod -l app=backend --timeout=120s
kubectl -n remedylog delete statefulset db --ignore-not-found
kubectl -n remedylog delete pvc db-data-db-0 --ignore-not-found
kubectl apply -f k8s/base/db-statefulset.yaml
kubectl -n remedylog rollout status statefulset/db --timeout=5m
kubectl -n remedylog exec -i db-0 -- sh -c 'psql -U "$POSTGRES_USER" -d remedylog -v ON_ERROR_STOP=1 --single-transaction' < remedylog.sql
kubectl apply -k k8s/overlays/local     # or your overlay; restores the HPA and replicas
kubectl -n remedylog rollout status deployment/backend-deployment --timeout=5m
```

- On a new volume the postgres image first runs `initdb` and a temporary server that listens only on the unix socket. The probes run `pg_isready -h 127.0.0.1`, so `db-0` becomes Ready, and `rollout status` returns, only once the real server listens on TCP.
- The `kubectl apply -f` above takes the base StatefulSet. If your overlay patches `StatefulSet/db` (storage class, volume size), apply the patched manifest from your overlay instead: `volumeClaimTemplates` cannot be changed on an existing StatefulSet, so a later `apply -k` would fail on a StatefulSet created from the base, and the new claim would get the base size and class.
- The `kubectl apply -k` at the end recreates `db-migrate` when its TTL has removed it; `goose up` then runs on the restored schema and logs `no migrations to run`.
