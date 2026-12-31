cp -R "$suite/recovery" .
mkdir -p current/blobs
cp original/blobs/* replacement/blobs/* current/blobs/
cp original/index current/original
cp replacement/index current/replacement
jq -s '.[0] as $old | .[1] as $new | $old |
  .images[0].index="original" |
  .images+=[($new.images[0] | .reference="127.0.0.1:5000/lab/marker:next" | .index="replacement")]' \
  original/images.json replacement/images.json >current/images.json
while read -r name _; do
  mkdir "$name"
  helm template app recovery -n "$name" --set mode="$name",changed=false --kube-version 1.37.0 >"$name/old.yaml"
  helm template app recovery -n "$name" --set mode="$name",changed=true --kube-version 1.37.0 --is-upgrade >"$name/new.yaml"
  case "$name" in
    format-*)
      jq --arg name "$name" --slurpfile images current/images.json '
        .dataFormats=[{subject:($name+"/Deployment/records/app/db"),mountPath:"/data",images:[
          {digest:$images[0].images[0].digest,reads:(if $name=="format-readable" then ["v1","v2"] else ["v1"] end),writes:"v1"},
          {digest:$images[0].images[1].digest,reads:["v1","v2"],writes:"v2"}]}]' "$profile" >"$name/profile.json" ;;
  esac
done < "$suite/recovery.plan"
