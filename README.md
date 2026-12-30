# helmscope

A local, read-only viewer that makes `helm template` output easy to read.
Point it at a folder of charts or helmfiles and it shows:

- **Manifests** grouped by the template that produced them, with labels and
  annotations folded away. Click any line to see the template lines that likely
  produced it.
- **Source** for the template, with every `include`/`template` helper it uses
  (followed transitively) linked to its `define`.
- **Map**: every rendered manifest as a card, grouped by namespace, like
  Headlamp's map: kind, name, a one-line summary (Service ports, Ingress hosts,
  PVC size, HPA range…), a replica badge on workloads, and a status dot when
  something needs a look. Filter by category or by status. Above the cards, a
  **Resources** panel shows:
  - per-workload QoS, pods, and requests/limits per pod and × replicas
  - namespace totals at current replicas, HPA max, and the rollout peak, plus
    PVC storage
  - notes (missing requests/limits, BestEffort pods, init containers that set
    the pod request, `spec.replicas` fighting an HPA)
  - a suggested ResourceQuota (rollout peak + adjustable headroom) and, when
    containers rely on defaults, a suggested LimitRange, ready to copy
- **Topology**: how a request travels: host → Ingress/Route/HTTPRoute →
  Service port → container port. Broken references (named targetPort with no
  matching container port, backend port missing on the Service, Service that
  selects nothing) are listed above the diagram.
- **Values provenance**: the final value of every key, which layer set it, and
  the values it overrode. Keys that no template reads directly are flagged.
- **Helmfile inventory**: releases for an environment with chart, version,
  `needs`, labels, and a dependency-order graph. Filter by namespace (click a
  chip to toggle, Shift+click or a namespace band to show only that one) or by
  name, and group the table, graph and sidebar by namespace. The filter is
  remembered per helmfile and environment. Pick a release to render it.
  The inventory's **Map** and **Topology** tabs render every release in the
  filter and merge the results, so totals, the ResourceQuota suggestion and
  Service → pod links cover a whole namespace, not one release. A single
  release's Map shows its own share and links to the namespace view for the
  quota. `installed: false` releases are left out.
- **Compare** with what is running: load an `oc get … -o yaml` export and
  every rendered object is matched on kind, namespace and name and marked
  drift, missing, extra (in the export, no render made it), hook or match.
  Available for a chart, a single release, and the whole inventory filter.
  The tab shows the exact `oc get` command for the kinds and namespaces the
  render produces.

### Remote charts

Charts don't have to be under the scan folder.

- **Helmfile mode**: a release's chart can live in a Helm repo, an OCI registry
  or anywhere else helmfile can fetch from. Only the helmfile and its values
  need to be local. The source shown is cached per chart version; click
  **Re-fetch chart** for unpinned releases or a version that was overwritten.
- **Charts mode**: click **+ Open remote chart** and enter one of these. The
  version can be exact, a range (`~1.4`), or empty for the latest.

| Form | Needs |
|---|---|
| `oci://nexus.example.com/helm/app` | `helm registry login nexus.example.com`, if it asks for a login |
| `nexus/app` | `helm repo add nexus https://…` and `helm repo update` |
| `https://…/app-1.4.0.tgz` | nothing; leave the version empty |

Pulled charts stay in the list until you click ✕. Your values and `--set` lines
are shared by all versions of a remote chart, so you can open another version
and see the same overrides against it. **Re-pull chart** replaces the cached
copy; if that fails, the old copy stays.

For a registry with a private CA, start helmscope with the extra `helm pull`
arguments it needs:

```bash
export HELMSCOPE_PULL_ARGS='--ca-file /etc/ssl/corp-ca.pem'    # or --insecure-skip-tls-verify
```

These are split on spaces and shown in command lines, so don't put passwords
there. helmscope never asks for or stores registry credentials.

### Compare sources

Load an export by hand (**Load export…**, drag and drop, or **Paste**), or
point helmscope at where exports live and it loads them by itself, the way
sops finds its key through `SOPS_AGE_KEY_FILE`:

```bash
export HELMSCOPE_LIVE='~/exports/{env}/{ns}.yaml'    # or -live '...'
./bin/helmscope ~/repos/app-deploy
```

- `{env}` is the environment picked in Helmfile mode (chart mode uses the same
  one); `{ns}` is each namespace the render lands in. One template can serve
  every environment and namespace.
- A folder (`~/exports/{env}/`) loads every `*.yaml`, `*.yml` and `*.json` in
  it; a glob (`~/exports/{env}/*-live.yaml`) loads every match.
- With a template set, the export command on the Compare tab writes straight
  to those paths, so the loop is: copy the command, run it where you have
  cluster access, click **reload**. Files that aren't there yet are listed.
- Loading a file by hand overrides the template until you click
  **use -live files**.
- The template is fixed when helmscope starts; the browser only sends the
  environment and namespace names, which must be plain names. The files may
  sit outside the scan root, which is where they belong: they hold Secret
  data and should not go into the chart repo.

It never talks to a cluster. It runs your own `helm` and `helmfile` binaries,
so the output is exactly what they produce. Compare works on a file you
export yourself.

## Run

```bash
make build
./bin/helmscope ~/repos/platform-charts      # then open http://127.0.0.1:8088
```

Or grab a prebuilt release from GitHub Releases or Nexus
(`$NEXUS_RAW_URL/helmscope/<tag>/`): one archive each for Linux, macOS
(universal: Intel and Apple Silicon) and Windows. See [Releases](#releases).

| Flag | Default | Meaning |
|---|---|---|
| `-root` / first arg | `.` | Folder scanned for `Chart.yaml`, `*.tgz`, `helmfile.yaml(.gotmpl)` and `helmfile.d/` |
| `-addr` | `127.0.0.1:8088` | Listen address. There is no login, so keep it on loopback |
| `-helm` | `helm` (`$HELMSCOPE_HELM`) | helm binary |
| `-helmfile` | `helmfile` (`$HELMSCOPE_HELMFILE`) | helmfile binary |
| `-kube-version` | helm's default (`$HELMSCOPE_KUBE_VERSION`) | Default `--kube-version` for `.Capabilities`, e.g. `1.30.0` for OCP 4.17 |
| `-timeout` | `90s` | Per helm/helmfile call |
| `-cache` | user cache dir | Where `helm pull` and `helmfile fetch` put remote charts |
| `-pull-args` | none (`$HELMSCOPE_PULL_ARGS`) | Extra `helm pull` arguments for remote charts, e.g. `--ca-file /etc/ssl/corp-ca.pem` |
| `-live` | none (`$HELMSCOPE_LIVE`) | Exported cluster snapshots for Compare: a file, folder or glob with `{env}` and `{ns}` placeholders, e.g. `~/exports/{env}/{ns}.yaml` |

`helm` and `helmfile` inherit your environment, so `HELM_REPOSITORY_CONFIG`,
`HELM_REGISTRY_CONFIG`, and Nexus credentials work as they do in your shell.

## What it runs

| View | Command |
|---|---|
| Chart render | `helm template <release> <chart> --namespace <ns> -f <your values> --set … --kube-version … --include-crds --debug` |
| Remote chart | `helm pull <ref> [--version=<v>] --destination <cache>` once, then rendered from the cached `.tgz` |
| Helmfile inventory | `helmfile --file <f> --environment <env> build --embed-values` |
| Release render | `helmfile … --selector name=<r>,namespace=<ns> template --skip-deps [--args --kube-version=…]` |
| Release source | local chart path read in place; otherwise `helmfile … fetch --output-dir <cache>` once per chart version, then cached |

The exact command line is shown in the toolbar and the Log tab.

## How to read the results

- **Line mapping is a best guess.** Go templates don't emit a source map, so a
  click matches the rendered key (`containerPort:`) or value against the
  template text. Helpers are listed so you can follow `include` chains.
- **Template errors are exact.** `template: web/templates/x.yaml:12:20` errors
  become links that open the file at that line.
- **Provenance follows Helm's merge rules.** Maps merge, lists replace, and
  `null` deletes a key. The chart layers are subchart `values.yaml` files, then
  the chart's `values.yaml`, then your values, then `--set`. For helmfile it's
  chart defaults, then each `values:` entry in order, then `set:`.
- **"unreferenced?" is a hint.** It means no template has a direct
  `.Values.<path>` (or a parent path). Values read through `with`, `range`,
  `tpl` or `index` show up as unreferenced too. Subchart `enabled` keys and
  `Chart.yaml` `condition:` keys count as referenced.
- **Map numbers follow scheduler rules.** A pod's effective request is
  max(app containers + sidecars, largest init container), so a big migration
  init container can set it. A missing request falls back to the limit, and a
  rendered LimitRange fills in defaults. A trailing `+` on a limit means some
  container has none, so the real ceiling is higher.
- **Replicas** come from `spec.replicas` (default 1) or an HPA targeting the
  workload (min–max). DaemonSets multiply by the node count you set.
  Deployments add `maxSurge` (default 25%) for the rollout peak, which is the
  number a ResourceQuota has to allow.
- **Quota suggestion** = rollout peak × (1 + headroom), rounded up. `limits.*`
  is left out while any container lacks a limit, because that quota would make
  the API reject those pods. If no LimitRange is rendered and containers lack
  values, a LimitRange is suggested (largest limits and smallest requests
  already in the namespace) and the quota is sized as if it were applied.
- **Topology uses the rendered YAML only.** Service → workload comes from
  selector labels against pod template labels. Ports are resolved by name or
  number. Anything referenced but not rendered shows as a dashed node.
- **Compare only checks fields the chart sets.** Anything only in the live
  object is a server default and is skipped (`clusterIP`, `protocol: TCP`,
  `terminationMessagePath`, `status`, `managedFields` …), except new keys in
  ConfigMap/Secret `data`, new items in named lists (an injected sidecar, an
  extra env var), and keys the server never fills in (`env`, `volumes`,
  `args`, `nodeSelector`, `tolerations` …) — those count as drift. Lists are
  matched by `name` (or `mountPath`, `containerPort`, `port`) rather than
  position; quantities compare by value (`500m` = `0.5`, `1Gi` = `1024Mi`);
  Secret `stringData` is compared as base64 `data`. `spec.replicas` under an
  HPA, `apiVersion`, and DeploymentConfig images set by image triggers are
  shown as notes, not drift. Extras skip objects with an owner, namespace
  defaults (`default`/`builder`/`deployer` SAs, `kube-root-ca.crt`), service
  account secrets and Helm release records. A hand-loaded export stays in the
  browser tab's memory and is never sent to the server or stored. `-live`
  files are read from disk on each load or reload and never cached. Either way
  they may hold Secret data, so treat the files accordingly.
- **Secrets from `helm-secrets`/sops** are whatever helmfile renders. Use it on
  environments where that's acceptable, or render without the secrets layer.
- **Secrets from `helm-secrets`/sops** are decrypted values, so they show up
  in the rendered manifests. Use it on environments where that's acceptable.

## SOPS keys

helm secrets / sops find age keys the usual ways (`SOPS_AGE_KEY_FILE`,
`%APPDATA%\sops\age\keys.txt`, `~/.config/sops/age/keys.txt`, …) from the
environment helmscope was started in. You can also give a key at runtime:

- Click **🔑 SOPS key** in the top bar and paste an `AGE-SECRET-KEY-1…` line,
  or load a `keys.txt`. The button then shows the matching `age1…` recipient.
- The key is held **in memory for that browser tab only**. Refreshing or
  closing the tab forgets it (the page tells the server on unload), and an
  idle tab's key expires after 8 hours. It's never written to disk, logged,
  shown in a command line, or sent back to the browser.
- helmscope passes it to helm/helmfile as `SOPS_AGE_KEY`, added to any
  `SOPS_AGE_KEY` already set. A `SOPS_AGE_KEY_FILE` pointing at a missing file
  is dropped for that call, because sops would otherwise stop there.
- When a render fails to decrypt, a hint names the recipients the file is
  encrypted to and says whether your key is one of them.

Every API call carries a per-tab `X-Helmscope-Session` header, and on loopback
the server only accepts `localhost`/`127.0.0.1` Host headers. That keeps other
web pages (including DNS-rebinding tricks) from calling the API or using a key.

## Layout

```text
main.go         flags, embedded UI, server
server.go       path guard, process runner, chart render API
charts.go       chart discovery; loads dir or .tgz charts (nested subchart .tgz too)
remote.go       remote charts: ref checks, helm pull, the chart cache
helmfile.go     helmfile discovery, build/template/fetch API
web/core.js     pure logic: manifest split, fold, map/resources, topology, provenance, mapping
web/app.js      UI
web/vendor/     js-yaml 4 (MIT), embedded
testdata/       sample chart, fake helm/helmfile used by tests
tools/lipo/     merges darwin amd64 + arm64 into one universal binary
scripts/        winres (exe metadata), sign-windows, package, verify-windows.ps1
build/windows/  exe manifest and icon
ci/Dockerfile   builder image for the GitLab pipeline
```

## Test

```bash
make test      # Go: vet + handler tests against fake helm/helmfile
make test-ui   # Node: core.js logic
```

## Releases

`make release VERSION=v1.2.3` builds three portable archives in `dist/`, with
no downloads (`GOPROXY=off`), and the output is reproducible:

| Archive | Contents |
|---|---|
| `helmscope_<v>_linux_amd64.tar.gz` | static binary |
| `helmscope_<v>_darwin_universal.tar.gz` | one binary for Intel and Apple Silicon, merged by `tools/lipo` (no Mac needed) |
| `helmscope_<v>_windows_amd64.zip` | `helmscope.exe` with version info, manifest and icon; Authenticode-signed when a certificate is configured |
| `SHA256SUMS` | hashes of the archives **and** the bare binaries |

Build needs: Go, `zip`, `x86_64-w64-mingw32-windres` (`binutils-mingw-w64-x86-64`),
and `osslsigncode` for signing. `ci/Dockerfile` bakes them into a builder image.

CI runs the same make targets:
- **GitHub** (`.github/workflows/release.yml`): test → build → verify on Linux,
  macOS and Windows (Windows: version info, Authenticode status, a run, and a
  Microsoft Defender scan) → on a `v*` tag, a GitHub release with build
  provenance attestations.
- **GitLab** (`.gitlab-ci.yml`): test → build → optional verify on your own
  Windows runner → on a tag, upload to Nexus raw.

### Getting `helmscope.exe` past corporate security tools

Unsigned Go executables get flagged by AV/EDR heuristics fairly often. The build
does what it can on its own; the rest needs your security team.

What the build does:
- **Version info, manifest and icon** (`scripts/winres.sh`): publisher,
  description and version show in Properties, and the manifest declares
  `asInvoker`, so it never asks for elevation. A bare exe with no metadata
  scores worse.
- **No packing or obfuscation**: no UPX or garble, both of which are classic
  malware traits. The Windows binary also keeps its symbol table (no `-s -w`).
- **Console app on loopback**: it listens on `127.0.0.1` by default, so no
  firewall prompt, and it only starts the `helm`/`helmfile` you already have.
- **Reproducible builds and hashes**: `SHA256SUMS` lists the exe's own hash,
  and anyone can rebuild the tag and get the same bytes.
- **Defender scan in CI**: `scripts/verify-windows.ps1` fails the build if
  Defender flags the release.

What actually gets it through, in order of effect:
1. **Sign it** with a certificate your endpoints trust: your enterprise CA's
   code-signing certificate, or a public one (EV or OV). Set:
   - GitHub: secrets `WINDOWS_SIGN_PFX_BASE64` (`base64 -w0 cert.pfx`) and
     `WINDOWS_SIGN_PFX_PASSWORD`; variable `WINDOWS_SIGN_TIMESTAMP_URL`
   - GitLab: File variable `WINDOWS_SIGN_PFX_FILE`, plus
     `WINDOWS_SIGN_PFX_PASSWORD` and `WINDOWS_SIGN_TIMESTAMP_URL` (use an
     internal TSA behind the air gap)

   Always timestamp, or the signature stops validating when the certificate
   expires. Set `WIN_COMPANY` to the certificate's organisation so the
   publisher and CompanyName match. Set `REQUIRE_WINDOWS_SIGNING=true` once
   the certificate is in place, so a tag can't ship unsigned.
2. **Allowlist** the signing certificate (better: it covers every future
   release) or the exe's SHA-256 from `SHA256SUMS` in your EDR.
3. **Test on a managed machine** before announcing a release: set
   `WINDOWS_RUNNER_TAG` in GitLab to run `verify:windows` on a corporate
   Windows runner, or run `scripts/verify-windows.ps1 -Zip <zip>` on a laptop.
4. If Defender itself flags it, submit the file as a false positive at
   https://www.microsoft.com/wdsi/filesubmission.

macOS: the binary is ad-hoc signed by the Go linker but not notarized, so a
browser download is quarantined. Run `xattr -d com.apple.quarantine helmscope`
once, or download it with `curl`. Notarizing needs an Apple Developer account.

## Status

Tested against the fake `helm`/`helmfile` in `testdata/bin` and in headless
Chrome; not yet against a real helmfile repo. The helmfile flags it uses
(`build --embed-values`, `fetch --output-dir`, global `--skip-deps`,
`--args`) are in helmfile v1's CLI. On helmfile 0.x, check `build --embed-values`
first: without it, values files show as unresolved paths in the layer list.
