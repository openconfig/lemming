# Lemming CI

## Presubmit

Any PR triggers the presubmit job. The presubmit creates GCE VM, sets up KNE instance, and runs tests in integration_tests folder.

See [remote-builder](https://github.com/GoogleCloudPlatform/cloud-builders-community/tree/master/remote-builder) for details on the remote builder.

## Release

### Lemming

Cloud Scheduler runs the `lemming-release` trigger every day at 07:00 UTC with
`cloudbuild/lemming-release.yaml`. It runs the lemming integration tests (see
`lemming-test.sh`), then builds and pushes
`us-west1-docker.pkg.dev/openconfig-lemming/release/lemming:ga`.

### Image lifecycle tags

After pushing `ga`, the release runs
`cloudbuild/deprecate-old-lemming-images.sh`, which tags every other lemming
image with `deprecated-public-image-<digest>`. To preview what it would tag,
run `PROJECT_ID=openconfig-lemming DRY_RUN=true cloudbuild/deprecate-old-lemming-images.sh`.

### Operator

To run release a new version of operator run: `go run ./cmd/release lemming VERSION`

The following steps are run:

1. Trigger prerelease tests in Cloud Build: deploys a simple 2 lemming topology (see operator-test.sh).
   1. Runs using the latest released version of lemming and builds operator from HEAD.
2. Create and push Git tag.
3. Push and push operator to GAR.

After push (not automated)

1. Modify operator/config/manager/kustomization.yaml `newTag` to the new version.
2. Run `kubectl kustomize operator/config/default > <kne-repo>/manifests/controllers/lemming/manifest.yaml`
3. Create PR to update manifest in kne.
