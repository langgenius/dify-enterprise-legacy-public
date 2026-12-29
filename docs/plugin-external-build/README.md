# External Plugin Builds (builderName: none)

When plugin-connector runs with `builderName: none`, the platform never
builds plugin images. You build and push them with your own pipeline; the
platform waits for the image to appear, then runs the plugin as usual.

`build.sh` in this directory does the whole job — it derives the exact
image reference the platform expects, builds the image, and pushes it.
It is fully self-contained (Dockerfile templates and container entrypoint
embedded): copying this one file to the build machine is enough.

## Prerequisites

One-time setup on the machine that builds images:

1. **Docker**, logged in to your registry with push permission:

   ```bash
   docker login registry.example.com
   ```

2. **unzip** (usually preinstalled) — `.difypkg` files are zip archives;
   the script uses it to read the plugin manifest and extract the package
   into the build context.

3. **The `dify` plugin CLI.** Install it following
   <https://github.com/langgenius/dify-plugin-daemon#cli>, then verify it
   is on your `PATH`:

   ```bash
   dify version
   ```

   If you keep it elsewhere, point the script at it with
   `export DIFY_PLUGIN_CLI=/path/to/dify`.

4. **Two values from your platform operator** (whoever manages the helm
   deployment):

   | Value | Where it comes from | Example |
   |---|---|---|
   | image prefix | the connector's `builder.none.imagePrefix` config value (derived from the helm chart's `plugin_connector` values) | `registry.example.com/dify-plugins` |
   | base image | your EE release's plugin base image (see [Base images](#base-images)) | `registry.example.com/dify/dify-ee-plugin-build-base-python-3.12:<release-tag>` |

## Build and push a plugin image

**Step 1.** Have the plugin package (`.difypkg` file) you are installing
in Dify on the build machine.

**Step 2.** Run the script with your two operator-provided values:

```bash
./build.sh \
  --pkg ./langgenius-aws_0.0.1.difypkg \
  --prefix registry.example.com/dify-plugins \
  --base-image registry.example.com/dify/dify-ee-plugin-build-base-python-3.12:<release-tag>
```

It prints the derived image reference, builds, and pushes. Add `--dry-run`
first if you want to see the Dockerfile and image reference without
building anything.

**Step 3.** Install the plugin in Dify (if you haven't already).

That's it. Order doesn't matter:

- Pushed **before** installing → the install starts immediately.
- Installed **before** pushing → the plugin waits for the image and starts
  automatically within ~5 minutes of your push.

## Checking a waiting install

If a plugin was installed before its image was pushed, it sits in the
`WaitingImage` state. To see what the platform is waiting for:

```bash
kubectl get dp -n <namespace>
```

To print the exact image reference a plugin is waiting on:

```bash
kubectl get dp -n <namespace> <plugin-name> -o jsonpath='{.status.message}' | awk '{print $NF}'
```

You can pass that value straight to the script via `--image`, which skips
derivation entirely (no `dify` CLI needed):

```bash
./build.sh \
  --pkg ./langgenius-aws_0.0.1.difypkg \
  --image registry.example.com/dify-plugins/aws-1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d:0.0.1 \
  --base-image registry.example.com/dify/dify-ee-plugin-build-base-python-3.12:<release-tag>
```

If the image is not pushed within the daemon launch timeout (helm
`plugin_daemon.maxLaunchSeconds`, default 3600s), the install shows as
failed in Dify — but the instance keeps waiting, so a later push still
brings it up, and re-installing converges.

## Using your own push pipeline

If images must go through your organization's push pipeline (signing,
scanning, promotion) instead of a direct `docker push`, stop the script at
the stage you need:

| Flag | Stops after | You get |
|---|---|---|
| `--dry-run` | derivation | the exact image reference and rendered Dockerfile, nothing built |
| `--no-push` | build | the image in the local docker daemon, tagged with its exact reference |
| `--save <path.tar>` | build + export | the same, plus a `docker save` tarball (implies `--no-push`) |

Your pipeline may retag or stage the image internally, but the **final name
in the registry must be the exact reference the script printed** — the
platform looks for that name and nothing else.

## Using a PyPI mirror

If the build machine can't reach pypi.org, add:

```bash
--pip-mirror https://pypi.example.com/simple
```

The script wires it into the generated Dockerfile for both the pip and uv
variants. (Building with your own pipeline instead? pip:
`pip install -r requirements.txt -i <mirror-url> --trusted-host <mirror-host>`;
uv: `ENV UV_DEFAULT_INDEX=<mirror-url>`.)

## Base images

Use the base image matching your EE release (`generatorConf` in your helm
values is authoritative):

| EE release | Python base image |
|---|---|
| (your release) | see `plugin_connector.generatorConf` in your deployed helm values |

## Image naming contract

Background — `build.sh` computes this for you:

```
filename : {vendor}@{name}@{version}@{checksum}.difypkg   (assigned by the platform)
ID       : hex(md5(checksum))
image    : {imagePrefix}/{name}-{ID}:{version}
```

- `imagePrefix` is the connector's `builder.none.imagePrefix` — your `--prefix`.
- `checksum` is the Dify plugin checksum, computed by the official
  `dify` plugin CLI (`dify plugin checksum <pkg>`). It is a recursive
  sha256 digest over package contents — do not attempt to reimplement it.
- This formula is a frozen compatibility contract, pinned by tests in this
  repository (`server/pkg/plugin/naming_contract_test.go`).

## Image content requirements

Only relevant if you replace `build.sh`/the templates with your own
pipeline — except the last two, which always apply:

- Start from the release's plugin base image (map above).
- The container must run a serverless HTTP server on `0.0.0.0:8080`
  (the entrypoint embedded in `build.sh` does this — copy the
  `EMBED_ENTRYPOINT` heredoc body verbatim).
- A TCP liveness probe hits port 8080 after a 30s initial delay.
- All platform configuration (daemon URL, credentials, global plugin envs)
  is injected as pod environment at deploy time — bake nothing in.
- **CPU architecture must match your cluster nodes.** `build.sh` targets
  `linux/amd64` by default (`--platform` to override). A mismatched image
  pulls successfully, then the container dies with `exec format error`
  and the plugin shows `Unhealthy` — check `kubectl logs` for this first
  when a freshly pushed image crash-loops.
- **Tags are immutable.** The platform pulls with `ImagePullPolicy: Always`;
  re-pushing a tag with different content causes undefined mixed-version
  behavior across pod restarts.

## Files

`build.sh` is the only file — the Dockerfile templates (pip and uv variants)
and the required container entrypoint are embedded in it as clearly marked
`EMBED_*` heredoc blocks. Building with a custom pipeline instead? Copy the
blocks out (or run `./build.sh --dry-run` to print the rendered Dockerfile).

The embedded entrypoint is pinned to the in-tree one by a CI test
(`server/pkg/generator/docs_pin_test.go`). The Dockerfile is not pinned: the
built-in builder runs under kaniko, which executes `RUN` as root and ignores
the base image's `USER`, while `docker` and `podman` honour it — so this
script raises privileges for the build steps and restores the runtime user
afterwards. The built-in builder also renders with the deployment's
`generatorConf` (e.g. for the official `langgenius` base images it skips the
apt-install step and may add a bytecode precompile step). The resulting image
is functionally equivalent to a built-in build, not byte-identical.

If your base image already ships the system packages (the official ones do)
or the build machine has no apt network access, pass `--skip-apt`. That also
restores the base image's non-root runtime user after the build steps —
`appuser` on the official images, or whatever you pass to `--runtime-user`.
