# Sourced by run.sh and storage.sh after common.sh. The caller defines prog, root, tmp, out, die and the state variables vf_home, live, leftover and finished.

tool_commit=d9bae288d96eeeaa7e0eac8441cbc551b79c28a4

now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
field() { printf '%s' "$1" | jq -r "$2"; }

destroy_vm() {
  pid=$(cat "$vf_home/$1/vfkit.pid" 2>/dev/null || true)
  "$vf" "$1" destroy || true
  if [ -e "$vf_home/$1" ] || { [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; }; then
    echo "$prog: $1 was not deleted" >&2
    leftover=1
  elif [ "$live" = "$1" ]; then
    live=
  fi
}

cleanup() {
  [ -z "$vf_home" ] || [ -z "$live" ] || destroy_vm "$live"
  [ -n "$vf_home" ] || return 0
  if [ -z "$leftover" ] && [ -z "$(find "$vf_home" -mindepth 1 -maxdepth 1 -type d ! -name images ! -name net)" ]; then
    rm -rf "$vf_home"
    vf_home=
  else
    echo "$prog: kept $vf_home; delete its VMs, then remove it" >&2
    leftover=1
  fi
}

finish() {
  status=$?
  trap '' HUP INT TERM
  cleanup || leftover=1
  rm -rf "$tmp"
  if [ -n "$leftover" ] || [ -z "$finished" ]; then status=3; fi
  exit "$status"
}
trap finish EXIT
trap 'exit 3' HUP INT TERM

# Nothing may reach a cluster other than the lab VMs.
umask 077
unset KUBECONFIG HELM_KUBECONTEXT VF_INFO VF_BUILT VF_FLAKE VF_READY_TIMEOUT
export HELM_CACHE_HOME=$tmp/helm/cache HELM_CONFIG_HOME=$tmp/helm/config HELM_DATA_HOME=$tmp/helm/data

# host_checks TOOL...: refuse an unsuitable host or output directory before anything is built or started.
host_checks() {
  [ "$(uname -s)-$(uname -m)" = Darwin-arm64 ] || die "Apple silicon macOS is required"
  for tool in "$@" netstat; do
    command -v "$tool" >/dev/null || die "$tool is required"
  done
  # The guest reaches every network the Mac reaches.
  netstat -rn -f inet > "$tmp/routes" || die "the routing table could not be read"
  ! awk '{ for (i = 4; i <= NF; i++) if ($i ~ /^utun/) f = 1 } END { exit !f }' "$tmp/routes" ||
    die "an IPv4 route goes through a tunnel interface; disconnect it first"
  netstat -rn -f inet6 > "$tmp/routes6" || die "IPv6 routes could not be read"
  awk '$4 ~ /^utun/ && $1 !~ /^(fe[89ab]|ff)/ && !($1 == "default" && $3 ~ /I/) {bad=1}
       END {exit bad}' "$tmp/routes6" || die "an IPv6 route goes through a tunnel interface"
  [ ! -e "$out" ] || die "$out exists"
  mkdir -p "$(dirname "$out")"
  out=$(cd "$(dirname "$out")" && pwd)/$(basename "$out")
}

build_vf() {
  pkg=$(nix build --no-link --print-out-paths "github:melonlorrd/vfkit-nix/$tool_commit#vf") || die "vf build failed"
  [ -x "$pkg/bin/vf" ] || die "vf unavailable"
  vf=$pkg/bin/vf
}

start_home() {
  run=$(date -u +%Y%m%d%H%M%S)
  export KUBEPACT_RUN=$run VF_FILE=$root/lab/vf.nix
  vf_home=$(mktemp -d /tmp/kubepact-lab.XXXXXX)
  export VF_HOME=$vf_home
  "$vf" list > "$tmp/vms" || die "cannot check VM state"
  awk 'NR > 1 && $3 != "absent" {bad=1} END {exit bad || !NR}' "$tmp/vms" || die "unexpected VM state"
}

start_vm() {
  live=$vm
  "$vf" "$vm" up || die "VM startup failed"
  "$vf" "$vm" ssh "sudo /usr/local/sbin/kubepact-isolate check $1" || die "guest isolation check failed"
}

vm_k3s() { "$vf" "$vm" ssh "sudo k3s $*"; }
kc() { vm_k3s kubectl "$@"; }

# read_node: set node and node_name from the VM.
read_node() {
  kc get nodes -o json > "$tmp/nodes"
  jq -e '(.items | length) == 1' "$tmp/nodes" >/dev/null || die "expected exactly one node"
  node=$(jq -c '.items[0].status.nodeInfo | {kubeletVersion, containerRuntimeVersion, kernelVersion, osImage, architecture}' "$tmp/nodes")
  node_name=$(jq -r '.items[0].metadata.name' "$tmp/nodes")
}

node_matches() {
  printf '%s' "$node" | jq -e --arg arch "$(jq -r '.pools[0].platform | ltrimstr("linux/")' "$profile")" --arg kubelet "v$(jq -r '.pools[0].kubelet' "$profile")" \
    '.architecture == $arch and (.kubeletVersion | split("+")[0]) == $kubelet and (.containerRuntimeVersion | startswith("containerd://"))' \
    > /dev/null
}

# scrub_ids: replace UIDs and IPs, and the node name in scrub_node, in every string of a JSON document.
scrub_ids() {
  jq --arg node "${scrub_node:-}" 'walk(if type == "string" then
      (if $node == "" then . else split($node) | join("<node>") end)
      | gsub("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}"; "<uid>") | gsub("[0-9]+([.][0-9]+){3}"; "<ip>")
    else . end)'
}
