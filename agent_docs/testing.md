# Testing & CI/CD

## CI/CD Pipeline

Workflow: `.github/workflows/jobs.yml`

### Triggers
- **Push to version tag** (`v[0-9]+.[0-9]+.[0-9]+`): Full build and release
- **PR with `ok-to-test` label**: Build and run integration tests
- **Manual dispatch**: Release specific version

### Pipeline Stages

1. **Build Installer** - Builds both online and offline installers (matrix: online/offline)
2. **Test Remote Install** - Provisions GCP VM, tests remote SSH-based installation (PRs only)
3. **Test Local Install** - Provisions GCP VM, tests local installation (PRs only)
4. **Publish Release** - Creates GitHub release with artifacts (tags only)

### Concurrency

Pipeline uses `concurrency: group: limit-to-one` to prevent parallel runs.

## Integration Tests

### PR Quay Image Resolution

For approved PRs, both Actions installer workflows fetch only `.env` from the
exact PR head SHA. The trusted resolver in `.github/scripts/resolve-pr-quay-image.sh`
parses `QUAY_IMAGE` as data and permits only versioned tags from
`registry.redhat.io/quay/quay-rhel8`. Missing, duplicate, or invalid values and API
errors fail the job rather than falling back to the base branch's Quay image.

The resolved image is used for pulling, archiving, installer build arguments,
and online-test pre-pulls. Other image variables and credentialed job code still
come from the trusted base checkout. Release runs retain the image selection
from their checked-out release tag.

Run the resolver and workflow-propagation tests without Docker, GitHub access,
or cloud credentials:

```bash
go test ./test/ci -v
```

These tests also run as part of `go test ./...` in PR Check. Changes to the
`pull_request_target` workflow must land in the base branch before they affect
other PR runs. This resolver does not change the separate Prow configuration in
`openshift/release`.

### Requirements

- PRs require the `ok-to-test` label to trigger integration tests
- Tests use Terraform to provision RHEL VMs on Google Cloud

### Test Matrix

Both online and offline installers are tested with:
- **Remote Install**: CLI runs locally, deploys to remote VM via SSH
- **Local Install**: CLI runs on the target VM itself

### Image Upgrade Validation

Use a validation PR to exercise the installer suites after an image update and
keep any required compatibility fixes together. Before considering the new image
validated:

- Confirm the image-pull and build logs reference the intended `QUAY_IMAGE` tag.
- Verify both online and offline installer builds succeed.
- Verify local and remote installation for both installer types.
- Review the extended suite, including TLS, storage, health, and upgrade tests.
- Record the tested image tag, PR commit, and any unresolved failures in the PR.

Apply `ok-to-test` to start the Actions suites. After pushing fixes, review the new
commit and reapply the label so the results cover that exact revision.

### Test Scenarios

Each test run verifies:

1. **Fresh Installation**
   - Install Quay with `--initPassword password`
   - Verify Quay is accessible

2. **Image Mirroring**
   - Use oc-mirror to push images to the registry
   - Validates real-world usage

3. **Upgrade**
   - Upgrade the installation
   - Verify services restart correctly

4. **Uninstall**
   - Remove all components with `--autoApprove`

5. **PostgreSQL to SQLite Migration**
   - Install old version (v1.3.10) with PostgreSQL backend
   - Push test image (busybox)
   - Upgrade with new binary (migrates to SQLite)
   - Pull test image to verify data integrity

## Local Testing

### Vagrant Environment

Located in `test/`:
- `Vagrantfile` - Defines test VM
- `Makefile` - Test automation targets

### Running Tests Locally

```bash
cd test

# Run all tests (install, sudo-install, sudo-upgrade)
make

# Individual test targets
make test-install        # Non-root installation test
make test-sudo-install   # Root installation test
make test-sudo-upgrade   # Upgrade from OLD_VERSION (default: 1.2.9)

# Test a specific version
make test-install VERSION=1.3.10

# Keep VM running after test for debugging
make test-install DEBUG=1
```

## Test Infrastructure

### Terraform Contexts

Located in `.github/workflows/`:
- `local-online-installer/` - Local install, online mode
- `local-offline-installer/` - Local install, offline mode
- `remote-online-installer/` - Remote install, online mode
- `remote-offline-installer/` - Remote install, offline mode

### GitHub Actions

Custom actions in `.github/actions/`:
- `setup-terraform/` - Initializes Terraform and provisions VM
- `mirror/` - Runs oc-mirror to test image mirroring
