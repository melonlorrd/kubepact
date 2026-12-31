# The registry serves the same index, manifest and config bytes used for prediction.
TZ=UTC touch -t 202001010000 "$tmp/marker"
COPYFILE_DISABLE=1 tar --format ustar --uid 0 --gid 0 --uname root --gname root -cf "$tmp/layer" -C "$tmp" marker
gzip -n -c "$tmp/layer" > layer.gz
size() { wc -c < "$1" | tr -d ' '; }
snapshot() (
  mkdir -p "$1/blobs"
  jq -nc --arg path "$2" --arg version "$3" --arg layer "sha256:$(sha "$tmp/layer")" '
    {os:"linux",architecture:"arm64",config:{Entrypoint:["/marker"],Env:["PGDATA="+$path,"BUILD="+$version]},
     rootfs:{type:"layers",diff_ids:[$layer]}}' > "$tmp/config"
  config=$(sha "$tmp/config")
  cp "$tmp/config" "$1/blobs/$config"
  jq -nc --arg config "sha256:$config" --argjson csize "$(size "$tmp/config")" \
    --arg layer "sha256:$(sha layer.gz)" --argjson lsize "$(size layer.gz)" '
    {schemaVersion:2,mediaType:"application/vnd.oci.image.manifest.v1+json",
     config:{mediaType:"application/vnd.oci.image.config.v1+json",digest:$config,size:$csize},
     layers:[{mediaType:"application/vnd.oci.image.layer.v1.tar+gzip",digest:$layer,size:$lsize}]}' > "$tmp/manifest"
  manifest=$(sha "$tmp/manifest")
  cp "$tmp/manifest" "$1/blobs/$manifest"
  jq -nc --arg hash "sha256:$manifest" --argjson size "$(size "$tmp/manifest")" '
    {schemaVersion:2,mediaType:"application/vnd.oci.image.index.v1+json",
     manifests:[{digest:$hash,size:$size,mediaType:"application/vnd.oci.image.manifest.v1+json",
     platform:{os:"linux",architecture:"arm64"}}]}' > "$1/index"
  jq -nc --arg hash "sha256:$(sha "$1/index")" '
    {apiVersion:"kubepact.dev/v1alpha1",blobs:"blobs",images:[{reference:"127.0.0.1:5000/lab/marker:stable",index:"index",digest:$hash}]}' > "$1/images.json"
)
snapshot original /data/db initial
snapshot retained /data/db initial
if [ "$mode" = rollback ]; then
  snapshot replacement /data/db updated
else
  snapshot replacement /srv/db updated
fi
cp -R "$suite/rollback" .
for name in kept moved; do
  mkdir "$name"
  cp "$suite/data.yaml" "$name/old.yaml"
  cp "$suite/data.yaml" "$name/new.yaml"
done
for name in retag-control republished; do
  mkdir "$name"
  helm template app rollback -n "$name" --kube-version 1.37.0 --set tag=stable > "$name/old.yaml"
  helm template app rollback -n "$name" --kube-version 1.37.0 --set tag=next > "$name/new.yaml"
done
