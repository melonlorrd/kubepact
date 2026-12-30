for name in compatible mixed lost; do
  mkdir "$name"
  cp "$suite/service.yaml" "$name/old.yaml"
  sed 's/echo old/echo new/' "$name/old.yaml" > "$name/new.yaml"
done
sed 's/targetPort: http/targetPort: web/;s/name: http/name: web/' compatible/new.yaml > mixed/new.yaml
sed 's/targetPort: http/targetPort: absent/' compatible/new.yaml > lost/new.yaml
mkdir defaulted
sed 's/port: 80, targetPort: http/port: 8080, targetPort: 8080/' compatible/old.yaml > defaulted/old.yaml
sed 's/port: 80, targetPort: http/port: 8080, targetPort: 0/' compatible/new.yaml > defaulted/new.yaml
for name in unchanged openldap; do
  mkdir "$name"
  cp "$suite/selector.yaml" "$name/old.yaml"
  sed 's/"3600"/"3601"/' "$name/old.yaml" > "$name/new.yaml"
done
sed 's|io/name: app,|io/name: app-ltb,|g' unchanged/new.yaml > openldap/new.yaml
cp -R "$suite/chart" .
for name in early late; do
  mkdir "$name"
  weight=-1
  [ "$name" != late ] || weight=1
  echo "upgrade: true" > "$name/values.yaml"
  echo "weight: $weight" >> "$name/values.yaml"
  helm template app chart -n "$name" --kube-version 1.37.0 > "$name/old.yaml"
  helm template app chart -n "$name" --kube-version 1.37.0 --is-upgrade -f "$name/values.yaml" > "$name/new.yaml"
done
for name in stale refreshed; do
  mkdir "$name"
  cp "$suite/config.yaml" "$name/old.yaml"
  sed 's/mode: old/mode: new/' "$name/old.yaml" > "$name/new.yaml"
done
sed 's/revision: first/revision: second/' stale/new.yaml > refreshed/new.yaml
