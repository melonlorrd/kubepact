#!/bin/sh
# Offline test of lab/run.sh with stub nix, helm, netstat and vf. Boots no VM.
# Usage: sh lab/run_test.sh
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || { echo "skipped: run.sh requires Apple silicon macOS"; exit 0; }
T=$(mktemp -d)
trap 'chmod -R u+w "$T"; rm -rf "$T"' EXIT
mkdir -p "$T/repo" "$T/bin" "$T/pkg/bin"

for f in "$root"/*; do
  case $f in */lab | */testdata) cp -R "$f" "$T/repo/" ;; *) ln -s "$f" "$T/repo/" ;; esac
done
for v in 0.24.1 0.25.2; do echo "dex-$v.tgz sha256:$(echo "chart $v" | shasum -a 256 | cut -d' ' -f1)"; done > "$T/repo/lab/collect.lock"

cat > "$T/bin/nix" <<EOF
#!/bin/sh
echo $T/pkg
EOF

cat > "$T/bin/netstat" <<'EOF'
#!/bin/sh
echo "Destination Gateway Flags Netif"
echo "default 192.168.0.1 UGScg en0"
if [ "$3" = inet6 ]; then
  echo "default fe80::1%utun1 UGcIg utun1"
  [ "$KT_SCENARIO" != tunnel6 ] || echo "fd00::/8 link#5 Uc utun2"
  exit 0
fi
[ "$KT_SCENARIO" != tunnel ] || echo "10.0.0.0/8 link#20 UCS utun3"
EOF

cat > "$T/bin/helm" <<EOF
#!/bin/sh
case \$1 in
  pull) echo "chart \$6" > "\$8/dex-\$6.tgz" ;;
  template)
    v=\${3##*dex-}; v=\${v%.tgz}
    case "\$*" in *runAsUser*) d=\$v-repaired ;; *runAsNonRoot*) d=\$v ;; *) d=\$v-unenforced ;; esac
    cat $T/repo/testdata/nonroot/releases/\$d/rendered.yaml
    [ "\$KT_SCENARIO" != render_differs ] || echo "# changed" ;;
esac
EOF

cat > "$T/pkg/bin/vf" <<EOF
#!/bin/sh
rel=$T/repo/testdata/nonroot/releases
vm=\$1 cmd=\${2:-} sc=\$KT_SCENARIO
echo "\$*" | cut -c1-60 >> $T/calls
case \$vm in list) echo NODE; exit 0 ;; esac
case \$cmd in
  up)
    echo "up \$vm predictions=\$([ -f \$KT_OUT/predictions.sha256 ] && echo yes || echo no) home=\$VF_HOME" >> $T/calls
    mkdir -p "\$VF_HOME/\$vm"
    sleep 300 >/dev/null 2>&1 &
    echo \$! > "\$VF_HOME/\$vm/vfkit.pid" ;;
  destroy)
    [ "\$sc" != destroy_fail ] || exit 1
    kill "\$(cat "\$VF_HOME/\$vm/vfkit.pid")" 2>/dev/null || :
    rm -rf "\${VF_HOME:?}/\$vm" ;;
  ssh)
    case \$3 in
      *kubepact-isolate*) [ "\$sc" != insecure ] ;;
      *"get nodes"*)
        [ "\$sc" != interrupt ] || kill -TERM "\$KT_HARNESS_PID"
        v=v1.37.0+k3s1; [ "\$sc" != wrong_kubelet ] || v=v1.36.4+k3s1
        echo '{"items":[{"metadata":{"name":"node-x"},"status":{"nodeInfo":{"kubeletVersion":"'\$v'","containerRuntimeVersion":"containerd://2.0.0","kernelVersion":"6.12","osImage":"Debian","architecture":"arm64"}}}]}' ;;
      *apply*) cat >/dev/null; echo x >> "\$VF_HOME/\$vm/applied" ;;
      *wait*) [ "\$sc" != baseline_never ] ;;
      *"get events"*) echo '{"items":[{"involvedObject":{"kind":"Pod","name":"dex-new"},"type":"Warning","reason":"Failed","message":"on node-x at 10.42.0.7:5558"}]}' ;;
      *crictl*) echo '{"status":{"repoDigests":["h@'\$(jq -r '.images[0].digest' \$rel/0.25.2/release.json)'"]}}' ;;
      *"get deployment"*)
        n=\$(wc -l < "\$VF_HOME/\$vm/applied")
        if [ "\$n" -lt 2 ]; then
          digest=\$(jq -r '.images[0].digest' \$rel/0.24.1/release.json); state='{"running":{}}'; id=h@\$digest; ready=true; rev=1 hash=old
        else
          digest=\$(jq -r '.images[0].digest' \$rel/0.25.2/release.json); rev=2 hash=new; id=h@\$digest; ready=true; state='{"running":{}}'
          case \$vm-\$sc in
            *-broken-* | *-started_broken) state='{"waiting":{"reason":"CreateContainerConfigError","message":"container has runAsNonRoot and image has non-numeric user (dex) (pod: dex-new_dex(0a1b2c3d-0000-4000-8000-0123456789ab))"}}'; id=; ready=false ;;
          esac
          [ "\$sc" != started_broken ] || { state='{"running":{}}'; id=h@\$digest; ready=true; }
          [ "\$sc" != wrong_digest ] || id=h@sha256:0000
          [ "\$sc" != pull_backoff ] || { state='{"waiting":{"reason":"ImagePullBackOff"}}'; id=; ready=false; }
        fi
        jq -n --arg rev \$rev --arg hash \$hash --arg id "\$id" --argjson state "\$state" --argjson ready \$ready --argjson n \$n '
          def pod(\$h; \$r; \$s; \$i): {kind: "Pod", metadata: {name: ("dex-" + \$h), labels: {"pod-template-hash": \$h}},
            status: {conditions: [{type: "Ready", status: (if \$r then "True" else "False" end)}],
              containerStatuses: [{name: "dex", image: "i", imageID: \$i, containerID: (if \$s.running then "c" else "" end), state: \$s}]}};
          {items: (([{kind: "Deployment", metadata: {annotations: {"deployment.kubernetes.io/revision": \$rev}},
                    status: {conditions: [{type: "Available", status: "True", reason: "Up"}]}},
                   {kind: "ReplicaSet", metadata: {annotations: {"deployment.kubernetes.io/revision": \$rev}, labels: {"pod-template-hash": \$hash}}},
                   pod(\$hash; \$ready; \$state; \$id)]) + (if \$n > 1 then [pod("old"; true; {running: {}}; "x")] else [] end))}' ;;
      *) : ;;
    esac ;;
esac
EOF
cat > "$T/bin/jq" <<EOF
#!/bin/sh
if [ "\$KT_SCENARIO" = missing_prediction ]; then
  case "\$*" in
    *predictions/broken.json*)
      for file do :; done
      "$(command -v jq)" '.results=[]' "\$file" > "\$file.tmp" && mv "\$file.tmp" "\$file"
      ;;
  esac
fi
exec "$(command -v jq)" "\$@"
EOF
chmod +x "$T/bin/jq" "$T/bin/nix" "$T/bin/netstat" "$T/bin/helm" "$T/pkg/bin/vf"

failed=0
# scenario NAME EXPECTED-EXIT
scenario() {
  : > "$T/calls"
  code=0
  KT_SCENARIO=$1 KT_OUT=$T/out/$1 KUBEPACT_WAIT=2 KUBEPACT_POLL=1 KUBEPACT_SETTLE=1 PATH=$T/bin:$PATH \
    sh "$T/repo/lab/run.sh" "$T/out/$1" > "$T/log" 2>&1 || code=$?
  if [ "$code" = "$2" ]; then echo "ok   $1 -> $code"; else echo "FAIL $1: exit $code, want $2"; tail -5 "$T/log"; failed=1; fi
}
expect() { sh -c "$2" || { echo "FAIL $1"; failed=1; }; }

scenario ok 0
expect "predictions precede the first up" "grep '^up ' $T/calls | grep -qv 'predictions=no' && ! grep -q 'predictions=no' $T/calls"
expect "every VM is destroyed" "[ \$(grep -c ' destroy' $T/calls) -ge 3 ] && [ -z \"\$(find /tmp -maxdepth 1 -name 'kubepact-lab.*' -newer $T/repo)\" ]"
expect "the rejection is recorded without the node name" "jq -e '.candidate.outcome == \"rejected\" and .candidate.previousReady' $T/out/ok/observations/broken.json >/dev/null && ! grep -rqE 'node-x|10[.]42|0a1b2c3d' $T/out/ok/observations"
expect "the gate passed" "jq -e .gate $T/out/ok/summary.json >/dev/null"
expect "predictions are read-only" "[ ! -w $T/out/ok/predictions/broken.json ]"
scenario missing_prediction 3
expect "missing prediction stops before VM start" "! grep -q '^up ' $T/calls && grep -q 'missing or ambiguous' $T/log"
scenario started_broken 1
scenario pull_backoff 2
scenario baseline_never 2
scenario wrong_kubelet 2
scenario wrong_digest 2
scenario render_differs 3
expect "no VM starts after a render mismatch" "! grep -q '^up ' $T/calls"
scenario tunnel 3
expect "no VM starts with a tunnel route" "! grep -q '^up ' $T/calls"
scenario tunnel6 3
expect "no VM starts with a private IPv6 tunnel route" "! grep -q '^up ' $T/calls"
scenario insecure 3
expect "isolation failure stops before cluster access" "grep -q 'destroy' $T/calls && ! grep -q 'get nodes' $T/calls"
scenario destroy_fail 3
home=$(sed -n 's/.* home=//p' "$T/calls" | head -1)
expect "the VM directory is kept when destroy fails" "[ -d '$home' ]"
expect "no further VM starts when destroy fails" "[ \$(grep -c '^up ' $T/calls) = 1 ]"
for pid in $(cat "$home"/*/vfkit.pid); do kill "$pid" 2>/dev/null || :; done
rm -rf "$home"

: > "$T/calls"
code=0
KT_SCENARIO=interrupt KT_OUT=$T/out/interrupt KUBEPACT_WAIT=2 KUBEPACT_POLL=1 KUBEPACT_SETTLE=1 PATH=$T/bin:$PATH \
  sh -c 'export KT_HARNESS_PID=$$; exec sh "$@"' sh "$T/repo/lab/run.sh" "$T/out/interrupt" > "$T/log" 2>&1 || code=$?
[ "$code" = 3 ] && echo "ok   interrupt -> 3" || { echo "FAIL interrupt: exit $code"; failed=1; }
expect "an interrupted case destroys its VM" "grep -q 'destroy' $T/calls"

exit "$failed"
