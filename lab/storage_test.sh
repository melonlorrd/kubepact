#!/bin/sh
# Offline test of lab/storage.sh with stub nix, helm, curl, netstat and vf. Boots no VM.
# Usage: sh lab/storage_test.sh
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || { echo "skipped: storage.sh requires Apple silicon macOS"; exit 0; }
T=$(mktemp -d)
trap 'chmod -R u+w "$T"; rm -rf "$T"' EXIT
mkdir -p "$T/repo" "$T/bin" "$T/pkg/bin" "$T/helm/linux-arm64"

for f in "$root"/*; do
  case $f in */lab | */testdata) cp -R "$f" "$T/repo/" ;; *) ln -s "$f" "$T/repo/" ;; esac
done
echo '#!/bin/sh' > "$T/helm/linux-arm64/helm"
tar -czf "$T/helm.tgz" -C "$T/helm" linux-arm64
echo '# other' >> "$T/helm/linux-arm64/helm"
tar -czf "$T/helm-other.tgz" -C "$T/helm" linux-arm64
for a in nexus3-4.45.1 nexus3-5.28.0 pgadmin4-1.62.0 pgadmin4-1.72.0; do
  echo "$a.tgz sha256:$(echo "chart $a" | shasum -a 256 | cut -d' ' -f1)"
done > "$T/repo/lab/collect.lock"
echo "helm-v4.3.3-linux-arm64.tar.gz sha256:$(shasum -a 256 "$T/helm.tgz" | cut -d' ' -f1)" >> "$T/repo/lab/collect.lock"

cat > "$T/bin/nix" <<EOF
#!/bin/sh
echo $T/pkg
EOF

cat > "$T/bin/netstat" <<'EOF'
#!/bin/sh
echo "Destination Gateway Flags Netif"
echo "default 192.168.0.1 UGScg en0"
[ "$KT_SCENARIO" != tunnel ] || echo "10.0.0.0/8 link#20 UCS utun3"
[ "$KT_SCENARIO" != tunnel_expire ] || echo "10.1.0.0/16 link#20 UCS utun3 1190"
[ "$KT_SCENARIO" != netstat_fails ] || exit 1
EOF

cat > "$T/bin/curl" <<'EOF'
#!/bin/sh
[ "$4" = https://get.helm.sh/helm-v4.3.3-linux-arm64.tar.gz ] || exit 1
if [ "$KT_SCENARIO" = wrong_helm ]; then cp "$KT_T/helm-other.tgz" "$3"; else cp "$KT_T/helm.tgz" "$3"; fi
EOF

cat > "$T/bin/helm" <<'EOF'
#!/bin/sh
rel=$KT_T/repo/testdata/storage/releases
case $1 in
  pull)
    if [ "$KT_SCENARIO" = wrong_chart ] && [ "$2-$6" = pgadmin4-1.72.0 ]; then echo tampered > "$8/$2-$6.tgz"
    else echo "chart $2-$6" > "$8/$2-$6.tgz"; fi ;;
  template)
    name=$(basename "$3" .tgz)
    case "$*" in
      *xenomorphism*) sed 's|docker.io/sonatype/nexus3:3.70.2-java11-ubi|docker.io/xenomorphism/nexus3:3.70.1@sha256:41aa0e45c60885f2712aa3b90832ef1f2c88db45f8d1f39bc9d24fdb3adb269c|' "$rel/$name/rendered.yaml" ;;
      *) cat "$rel/$name/rendered.yaml" ;;
    esac
    [ "$KT_SCENARIO-$name" != render_differs-nexus3-5.28.0 ] || echo "# changed"
    [ "$KT_SCENARIO" != override_ignored ] || [ "$name" != nexus3-4.45.1 ] || case "$*" in *xenomorphism*) echo "# changed" ;; esac ;;
esac
EOF

cat > "$T/pkg/bin/vf" <<'EOF'
#!/bin/sh
vm=$1 cmd=${2:-} sc=$KT_SCENARIO
echo "$*" | cut -c1-60 >> "$KT_T/calls"
case $vm in list) echo NODE; exit 0 ;; esac
d=$VF_HOME/$vm
chart=${vm##*-}
rel=$KT_T/repo/testdata/storage/releases
pw=KT-NEXUS-PW-7f3c91

pods() {
  ver=$(cat "$d/ver") gen=$(cat "$d/gen")
  case $chart in nexus3) path=/nexus-data claim=app-nexus3-data ;; *) path=/var/lib/pgadmin claim=app-pgadmin4 ;; esac
  jq -n --arg chart "$chart" --arg ver "$ver" --argjson gen "$gen" --arg sc "$sc" --arg path "$path" --arg claim "$claim" '
    def pod($uid; $term; $ok): {
      metadata: ({name: ("app-" + $chart + "-0"), uid: $uid} + (if $term then {deletionTimestamp: "2026-12-29T00:00:00Z"} else {} end)),
      spec: {
        containers: [{name: $chart, volumeMounts: [{name: "tmp", mountPath: "/tmp"}, {name: "data", mountPath: $path}]}],
        volumes: [{name: "tmp", emptyDir: {}},
                  (if $ver == "candidate" and $chart == "nexus3" then {name: "data", emptyDir: {}}
                   else {name: "data", persistentVolumeClaim: {claimName: $claim}} end)]},
      status: {podIP: "10.42.0.7", containerStatuses: [{name: $chart, image: ("docker.io/lab/" + $chart + ":" + $ver),
        imageID: ("docker.io/lab/" + $chart + "@sha256:" + $ver), ready: $ok,
        state: (if $ok then {running: {}} else {waiting: {reason: "ImagePullBackOff"}} end)}]}};
    {items: ([pod("0a1b2c3d-0000-4000-8000-01234567890" + ($gen | tostring); false; ($sc != "candidate_never" or $ver != "candidate"))]
      + (if $ver == "candidate" then [pod("0a1b2c3d-0000-4000-8000-0123456789ff"; true; true)] else [] end))}'
}

manifest() {
  ver=$(cat "$d/ver")
  case $chart-$ver in
    nexus3-baseline) f=$rel/nexus3-4.45.1/rendered.yaml ;;
    nexus3-candidate) f=$rel/nexus3-5.28.0/rendered.yaml ;;
    pgadmin4-baseline) f=$rel/pgadmin4-1.62.0/rendered.yaml ;;
    pgadmin4-candidate) f=$rel/pgadmin4-1.72.0/rendered.yaml ;;
  esac
  if [ "$chart-$ver" = nexus3-baseline ]; then
    sed 's|docker.io/sonatype/nexus3:3.70.2-java11-ubi|docker.io/xenomorphism/nexus3:3.70.1@sha256:41aa0e45c60885f2712aa3b90832ef1f2c88db45f8d1f39bc9d24fdb3adb269c|' "$f"
  else cat "$f"; fi |
    awk 'function flush() { if (doc != "" && !hook) printf "%s", doc; doc = ""; hook = 0 }
         /^---/ { flush() } /helm.sh\/hook/ { hook = 1 } { doc = doc $0 "\n" } END { flush() }'
  [ "$sc" != manifest_differs ] || printf -- '---\nkind: Extra\n'
}

case $cmd in
  up)
    [ "$sc" != inputs_change ] || echo '# x' >> "$KT_T/repo/lab/vf.nix"
    echo "up $vm predictions=$([ -f "$KT_OUT/predictions.sha256" ] && echo yes || echo no) home=$VF_HOME" >> "$KT_T/calls"
    mkdir -p "$d"
    sleep 300 >/dev/null 2>&1 &
    echo $! > "$d/vfkit.pid" ;;
  destroy)
    [ "$sc" != destroy_fail ] || exit 1
    kill "$(cat "$d/vfkit.pid")" 2>/dev/null || :
    rm -rf "$d" ;;
  ssh)
    c=$3
    echo "$c" >> "$KT_T/commands"
    case $c in
      *kubepact-isolate*) : ;;
      *"get nodes"*)
        [ "$sc" != interrupt ] || sleep 3
        v=v1.37.0+k3s1; [ "$sc" != wrong_kubelet ] || v=v1.36.4+k3s1
        echo '{"items":[{"metadata":{"name":"node-x"},"status":{"conditions":[{"type":"Ready","status":"True"}],"nodeInfo":{"kubeletVersion":"'$v'","containerRuntimeVersion":"containerd://2.0.0","kernelVersion":"6.12","osImage":"Debian","architecture":"arm64"}}}]}' ;;
      *"tar -C lab -xf -"*) cat > /dev/null; [ "$sc" != tar_fails ] || exit 1 ;;
      *"systemctl restart k3s"*) [ "$sc" != registry_fails ] || exit 1 ;;
      *"get storageclass"*) : ;;
      *"apply -f -"*) cat > "$d/storageclass.yaml"; [ "$sc" != storageclass_fails ] || exit 1 ;;
      *"lab/helm install"*)
        [ "$sc" != install_fails ] || exit 1
        echo baseline > "$d/ver"; echo 1 > "$d/gen" ;;
      *"lab/helm upgrade"*)
        echo candidate > "$d/ver"; echo 3 > "$d/gen"
        if [ "$chart" = nexus3 ] && [ "$sc" != nexus_present ]; then rm -f "$d/marker"; fi
        if [ "$chart" = pgadmin4 ] && [ "$sc" = pgadmin_missing ]; then rm -f "$d/marker" "$d/servers"; fi ;;
      *"lab/helm get manifest"*) manifest ;;
      *"get pods"*) pods ;;
      *"delete pod"*)
        echo 2 > "$d/gen"
        [ "$sc" != restart_missing ] || rm -f "$d/marker" ;;
      *"get pvc"*)
        if [ "$chart-$(cat "$d/ver")" = nexus3-candidate ]; then n=data-app-nexus3-0; else n=app-$chart; [ "$chart" != nexus3 ] || n=app-nexus3-data; fi
        echo '{"items":[{"metadata":{"name":"'$n'"},"status":{"phase":"Bound"}},{"metadata":{"name":"other"},"status":{"phase":"Bound"}}]}' ;;
      *"get events"*)
        echo '{"items":[{"type":"Warning","reason":"FailedScheduling","message":"pod (0a1b2c3d-0000-4000-8000-0123456789ab) on node-x at 10.42.0.7"},{"type":"Normal","reason":"Pulled","message":"x"}]}' ;;
      *"security/users"*)
        if [ ! -s "$d/pw" ]; then echo 000; elif [ -f "$d/marker" ]; then echo 200; else echo 401; fi ;;
      *"cat > /tmp/kubepact-servers.json"*) cat > "$d/servers_in"; [ "$sc" != copy_fails ] || exit 1 ;;
      *load-servers*) grep -q kubepact-lab "$d/servers_in" && touch "$d/servers" ;;
      *dump-servers*) if [ -f "$d/servers" ]; then echo true; else echo false; fi ;;
      *admin.password*)
        case $c in *" > /root/"*) echo "$pw" > "$d/pw" ;; *) echo "$pw" ;; esac ;;
      *"printf %s kubepact-lab"*) touch "$d/marker" ;;
      *"echo present"*)
        [ "$sc-$(cat "$d/ver")" != exec_error-candidate ] || exit 1
        if [ -f "$d/marker" ]; then echo present; else echo missing; fi ;;
    esac ;;
esac
EOF
chmod +x "$T/bin/"* "$T/pkg/bin/vf"

failed=0
# scenario NAME EXPECTED-EXIT
scenario() {
  : > "$T/calls"; : > "$T/commands"
  code=0
  KT_T=$T KT_SCENARIO=$1 KT_OUT=$T/out/$1 KUBEPACT_WAIT=3 KUBEPACT_POLL=1 PATH=$T/bin:$PATH \
    sh "$T/repo/lab/storage.sh" "$T/out/$1" > "$T/log" 2>&1 || code=$?
  if [ "$code" = "$2" ]; then echo "ok   $1 -> $code"; else echo "FAIL $1: exit $code, want $2"; tail -5 "$T/log"; failed=1; fi
}
expect() { sh -c "$2" || { echo "FAIL $1"; failed=1; }; }
obs() { echo "$T/out/$1/observations/$2.json"; }

scenario ok 0
o=$T/out/ok
expect "predictions precede the first up" "grep '^up ' $T/calls | grep -qv 'predictions=no' && ! grep -q 'predictions=no' $T/calls && [ \$(grep -c '^up ' $T/calls) = 2 ]"
expect "every VM is destroyed" "[ \$(grep -c ' destroy' $T/calls) -ge 2 ] && [ -z \"\$(find /tmp -maxdepth 1 -name 'kubepact-lab.*' -newer $T/repo)\" ]"
expect "predictions are read-only" "[ ! -w $o/predictions/nexus3.json ] && [ ! -w $o/predictions.sha256 ]"
expect "the administrator password is not recorded" "! grep -rq KT-NEXUS-PW $o && ! grep -q KT-NEXUS-PW $T/log"
expect "node name, IPs and UIDs are not recorded" "! grep -rqE 'node-x|10[.]42|0a1b2c3d' $o/observations"
expect "the nexus3 data is lost with the claim" "jq -e '.candidate.marker == \"missing\" and .oldClaim == \"deleted\" and .baseline.marker == \"present\" and .restart.marker == \"present\" and .baseline.claim == \"app-nexus3-data\" and .candidate.claim == null and .container == \"nexus3\" and .path == \"/nexus-data\" and .baseline.application == true and .restart.application == true and .candidate.application == false and .upgradeExit == 0 and .inconclusive == null' $(obs ok nexus3) >/dev/null"
expect "the pgadmin4 data is kept with its claim" "jq -e '.candidate.marker == \"present\" and .oldClaim == \"Bound\" and .candidate.claim == \"app-pgadmin4\" and .path == \"/var/lib/pgadmin\" and .baseline.application == true and .candidate.application == true and .candidate.ready == true and (.warnings | length) == 1' $(obs ok pgadmin4) >/dev/null"
expect "the gate passed" "jq -e '.gate and (.rows | length) == 2 and .imageOverrides[0].case == \"nexus3\"' $o/summary.json >/dev/null && grep -q xenomorphism $o/summary.md"
expect "only the nexus3 baseline has the image override" "[ \$(grep -c xenomorphism $T/commands) = 1 ] && grep 'helm install app lab/nexus3-4.45.1' $T/commands | grep -q xenomorphism"
expect "the lab StorageClass is created in both VMs" "[ \$(grep -c 'apply -f -' $T/commands) = 2 ]"
expect "helm runs with the k3s kubeconfig inside the VM" "grep -q 'sudo env KUBECONFIG=/etc/rancher/k3s/k3s.yaml lab/helm install' $T/commands"
scenario nexus_present 1
expect "the nexus3 mismatch is recorded" "jq -e '.rows[0].result == \"mismatch\" and (.gate | not)' $T/out/nexus_present/summary.json >/dev/null"
scenario pgadmin_missing 1
scenario restart_missing 2
expect "the restart control is reported" "jq -e '.inconclusive == \"the data did not survive a plain restart\"' $(obs restart_missing nexus3) >/dev/null"
scenario install_fails 2
scenario candidate_never 2
scenario exec_error 2
expect "an exec error is not a missing marker" "jq -e '.candidate.marker == null and (.inconclusive | test(\"could not be read\"))' $(obs exec_error nexus3) >/dev/null"
scenario manifest_differs 2
scenario storageclass_fails 2
expect "a failed StorageClass creation is inconclusive" "jq -e '.inconclusive == \"the StorageClass could not be created\"' $(obs storageclass_fails nexus3) >/dev/null && [ \$(grep -c '^up ' $T/calls) = 2 ]"
scenario tar_fails 2
expect "a failed chart copy is inconclusive" "jq -e '.inconclusive == \"the charts could not be copied into the VM\"' $(obs tar_fails nexus3) >/dev/null"
scenario registry_fails 2
expect "a failed registry configuration is inconclusive" "jq -e '.inconclusive == \"the registry configuration could not be applied\"' $(obs registry_fails nexus3) >/dev/null"
scenario copy_fails 0
expect "a failed application-data copy does not decide the case" "jq -e '.candidate.marker == \"present\" and .baseline.application == false and .inconclusive == null' $(obs copy_fails pgadmin4) >/dev/null"
scenario wrong_kubelet 2

cases=$T/repo/testdata/storage/cases.json
cp "$cases" "$T/cases.orig"
jq '(.cases[] | select(.name == "nexus3") | .profile) = "profiles/arm64-withheld.json"' "$T/cases.orig" > "$cases"
scenario unknown_prediction 1
cp "$T/cases.orig" "$cases"

scenario render_differs 3
expect "no VM starts after a render mismatch" "! grep -q '^up ' $T/calls"
scenario override_ignored 3
expect "no VM starts after an override mismatch" "! grep -q '^up ' $T/calls"
scenario wrong_chart 3
expect "no VM starts after a chart digest mismatch" "! grep -q '^up ' $T/calls"
scenario wrong_helm 3
expect "no VM starts after a Helm digest mismatch" "! grep -q '^up ' $T/calls"
scenario tunnel 3
expect "no VM starts with a tunnel route" "! grep -q '^up ' $T/calls"
scenario tunnel_expire 3
expect "no VM starts with a tunnel route that has an expiry" "! grep -q '^up ' $T/calls"
scenario netstat_fails 3
expect "no VM starts when the routing table cannot be read" "! grep -q '^up ' $T/calls"
scenario inputs_change 3
expect "a change to the inputs after the predictions is a harness error" "grep -q 'changed' $T/log && ! test -e $T/out/inputs_change/summary.json"
scenario destroy_fail 3
home=$(sed -n 's/.* home=//p' "$T/calls" | head -1)
expect "the VM directory is kept when destroy fails" "[ -d '$home' ]"
expect "no further VM starts when destroy fails" "[ \$(grep -c '^up ' $T/calls) = 1 ]"
for pid in $(cat "$home"/*/vfkit.pid); do kill "$pid" 2>/dev/null || :; done
rm -rf "$home"

: > "$T/calls"; : > "$T/commands"
KT_T=$T KT_SCENARIO=interrupt KT_OUT=$T/out/interrupt KUBEPACT_WAIT=3 KUBEPACT_POLL=1 PATH=$T/bin:$PATH \
  sh "$T/repo/lab/storage.sh" "$T/out/interrupt" > "$T/log" 2>&1 &
pid=$!
n=0
until grep -q '^up ' "$T/calls" || [ $n -ge 120 ]; do sleep 1; n=$((n + 1)); done
sleep 1
kill -TERM "$pid"
code=0
wait "$pid" || code=$?
[ "$code" = 3 ] && echo "ok   interrupt -> 3" || { echo "FAIL interrupt: exit $code"; failed=1; }
expect "an interrupted case destroys its VM" "grep -q ' destroy' $T/calls"

exit "$failed"
