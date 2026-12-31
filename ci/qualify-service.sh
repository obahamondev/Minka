#!/usr/bin/env bash
# Only the review-branch job's controller-generated /pulse fixture. No registry,
# credentials, mounts, published ports, deployment or externally supplied input.
set -euo pipefail
umask 077
test "$GITHUB_ACTIONS" = true
test "$GITHUB_REPOSITORY" = obahamondev/Minka
test "$GITHUB_REF" = refs/heads/codex/readiness-review
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "$(uname -m)" = aarch64
test "$(go env GOVERSION)" = go1.26.12
test -z "$(git status --porcelain)"
dir="$RUNNER_TEMP/arm-service"
mkdir "$dir"
cp ci/qualify-service-probe.go.txt "$dir/probe.go"
CGO_ENABLED=0 GOARM64=v8.0 GOPROXY=off go build -mod=readonly -trimpath -buildvcs=false \
  -ldflags='-s -w -buildid=' -o "$dir/probe" "$dir/probe.go"
chmod 0555 "$dir/probe"
cd "$RUNNER_TEMP/arm-validation"
digest() { sha256sum "$1" | cut -d' ' -f1; }
sha256sum --check SHA256SUMS
jq -e --arg sha "$GITHUB_SHA" '
 .schema=="minka.arm64.check.v1" and .controller_sha==$sha and .synthetic==true and
 .release_authorized==false and .rebuilds==2 and .accepted==3 and
 .service.compile.SHA==.candidate and .service.compile.Exit==0 and .service.tests==.tests and
 .service.purpose=="http-service" and .service.platform=="linux/arm64" and
 .service.material.health_path=="/pulse" and .service.material.handler!=.service.material.service_source and
 .service.config!=.validation.config and .service.manifest!=.validation.manifest and
 .service.executable!=.validation.executable and .service.archive!=.validation.archive
' proof.json
candidate="$(jq -er .candidate proof.json)"
config="$(jq -er .service.config proof.json)"
manifest="$(jq -er .service.manifest proof.json)"
layer="$(jq -er .service.layer proof.json)"
[[ $candidate =~ ^[0-9a-f]{40}$ ]]
for pin in "$config" "$manifest" "$layer"; do [[ $pin =~ ^sha256:[0-9a-f]{64}$ ]]; done
test "sha256:$(digest service.tar)" = "$(jq -er .service.archive proof.json)"
tar -xOf service.tar index.json | jq -e --arg pin "$manifest" '.manifests|length==1 and .[0].digest==$pin'
tar -xOf service.tar "blobs/sha256/${manifest#sha256:}" > "$dir/manifest.json"
test "sha256:$(digest "$dir/manifest.json")" = "$manifest"
jq -e --arg c "$config" --arg l "$layer" '.config.digest==$c and (.layers|length==1 and .[0].digest==$l)' "$dir/manifest.json"
tar -xOf service.tar "blobs/sha256/${config#sha256:}" > "$dir/config.json"
test "sha256:$(digest "$dir/config.json")" = "$config"
tar -xOf service.tar "blobs/sha256/${layer#sha256:}" > "$dir/root.tar"
test "sha256:$(digest "$dir/root.tar")" = "$layer"
test "$(tar -tf "$dir/root.tar")" = service
test "sha256:$(tar -xOf "$dir/root.tar" service | sha256sum | cut -d' ' -f1)" = "$(jq -er .service.executable proof.json)"
jq -e --slurpfile p proof.json '
 $p[0] as $x | .architecture=="arm64" and .os=="linux" and
 (.config | .User=="65532:65532" and .Entrypoint==["/service"] and .Cmd==null and .Env==null and
 (.ExposedPorts|keys)==["8080/tcp"] and .Labels["org.opencontainers.image.revision"]==$x.candidate and
 .Labels["io.minka.purpose"]=="http-service" and .Labels["io.minka.tests"]==$x.tests and
 .Labels["io.minka.service-source"]==$x.service.material.service_source and
 .Labels["io.minka.handler"]==$x.service.material.handler and
 .Labels["io.minka.candidate-source"]==$x.service.material.candidate_source and
 .Labels["io.minka.health-path"]=="/pulse" and .Labels["io.minka.binary"]==$x.service.executable)
' "$dir/config.json"

# Reuse the previous step's pinned scanner and exact DB for an independent scan.
echo 'fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595  trivy_0.77.0_Linux-ARM64.tar.gz' | sha256sum --check
tar -xzOf trivy_0.77.0_Linux-ARM64.tar.gz trivy | cmp - trivy
test "$(digest cache/db/trivy.db)" = "$(jq -er .db_sha256 scan.json)"
jq -e '.Version==2 and (.NextUpdate | sub("\\.[0-9]+Z$";"Z") | fromdateiso8601)>now' cache/db/metadata.json
scan() {
  env -i PATH=/usr/bin:/bin HOME="$PWD/home" LANG=C ./trivy --cache-dir "$PWD/cache" \
    image --disable-telemetry --skip-version-check --no-progress --skip-db-update --skip-java-db-update \
    --skip-vex-repo-update --offline-scan --input service.tar "$@"
}
scan --scanners vuln,secret --list-all-pkgs --format json --output "$dir/private-report.json"
jq -ec --slurpfile first scan.json '
 select(.SchemaVersion==2 and .ArtifactType=="container_image") |
 {trivy:"0.77.0",db_sha256:$first[0].db_sha256,db_updated:$first[0].db_updated,
 packages:([.Results[] | select(.Type=="gobinary" and (.Target|endswith("service"))) | .Packages[]?]|length),
 high_or_critical:([.Results[].Vulnerabilities[]? | select(.Severity=="HIGH" or .Severity=="CRITICAL")]|length),
 other_findings:([.Results[].Vulnerabilities[]? | select(.Severity!="HIGH" and .Severity!="CRITICAL")]|length),
 secrets:([.Results[].Secrets[]?]|length)}
' "$dir/private-report.json" > "$dir/scan.json"
jq -e '.packages>0 and .high_or_critical==0 and .secrets==0' "$dir/scan.json"
scan --format cyclonedx --output "$dir/service.cdx.json"
jq -e '.bomFormat=="CycloneDX" and (.components|length>0)' "$dir/service.cdx.json"

docker load --input service.tar
docker image inspect "minka-service:$candidate" | jq -e --arg id "$config" '
 length==1 and (.[0] | .Id==$id and .Os=="linux" and .Architecture=="arm64" and
 .Config.User=="65532:65532" and .Config.Entrypoint==["/service"] and (.Config.Cmd|length)==0)'
cid=''
probe_image=''
cleanup() {
  if [[ $cid =~ ^[0-9a-f]{64}$ ]]; then docker rm --force "$cid" >/dev/null; fi
  if [[ $probe_image =~ ^sha256:[0-9a-f]{64}$ ]]; then docker image rm "$probe_image" >/dev/null; fi
}
trap cleanup EXIT
flags=(--pull=never --ipc=none --read-only --cap-drop=ALL --security-opt=no-new-privileges=true
       --pids-limit=48 --cpus=1 --memory=128m --memory-swap=128m)
cid="$(docker create "${flags[@]}" --network=none "$config")"
[[ $cid =~ ^[0-9a-f]{64}$ ]]
docker inspect "$cid" | jq -e --arg id "$config" '.[0] |
 .Image==$id and .Path=="/service" and .Config.User=="65532:65532" and (.Mounts|length)==0 and
 (.HostConfig | .NetworkMode=="none" and .ReadonlyRootfs and .Privileged==false and .PidsLimit==48 and
 .RestartPolicy.Name=="no" and .CapDrop==["ALL"] and (.SecurityOpt|index("no-new-privileges=true")!=null) and
 .Memory==134217728 and .MemorySwap==134217728 and .NanoCpus==1000000000 and (.PortBindings|length)==0)'
docker start "$cid"
test -z "$(docker port "$cid")"
ready=false
for attempt in 1 2 3; do
  if timeout 5 docker exec "$cid" /service check; then ready=true; break; fi
  sleep 0.25
done
test "$ready" = true

# A separate scratch image sees only the service's disconnected loopback.
# The probe is never included in the app layer or mounted from the host.
probe_image="$(tar -C "$dir" -cf - probe | docker import -)"
[[ $probe_image =~ ^sha256:[0-9a-f]{64}$ ]]
timeout 15 docker run --rm "${flags[@]}" --network="container:$cid" --user=65532:65532 \
  "$probe_image" /probe | tee "$dir/checks.log"
printf 'GET /pulse 200\nPOST /pulse 405\nGET /pulse/missing 404\n' | cmp - "$dir/checks.log"
docker stop --time=6 "$cid"
docker inspect "$cid" | jq -e '.[0] | .State.Status=="exited" and .State.ExitCode==0 and
  .State.Running==false and .State.OOMKilled==false and .RestartCount==0'
jq -ce --argjson run "$GITHUB_RUN_ID" --argjson attempt "$GITHUB_RUN_ATTEMPT" \
  --arg checks "$(digest "$dir/checks.log")" --arg sbom "$(digest "$dir/service.cdx.json")" \
  --arg probe "$(digest "$dir/probe")" --slurpfile scan "$dir/scan.json" '
  {schema:"minka.service.ci.v1",controller:.controller_sha,run:$run,attempt:$attempt,
  candidate,tests,manifest:.service.manifest,archive:.service.archive,config:.service.config,
  executable:.service.executable,material:.service.material,probe_sha256:$probe,
  rebuilds,checks:3,results_sha256:$checks,sbom_sha256:$sbom,scan:$scan[0],synthetic:true,release_authorized:false,
  network:"none",self_check:true,http:[200,405,404],stopped:true,exit:0}' proof.json | tee "$dir/service.json"
cd "$dir"
sha256sum manifest.json config.json service.json scan.json checks.log service.cdx.json > SHA256SUMS
