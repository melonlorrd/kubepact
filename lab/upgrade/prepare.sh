for name in compatible mixed lost; do
  mkdir "$name"
  cp "$suite/service.yaml" "$name/old.yaml"
  sed 's/echo old/echo new/' "$name/old.yaml" > "$name/new.yaml"
done
sed 's/targetPort: http/targetPort: web/;s/name: http/name: web/' compatible/new.yaml > mixed/new.yaml
sed 's/targetPort: http/targetPort: absent/' compatible/new.yaml > lost/new.yaml
for name in unchanged openldap; do
  mkdir "$name"
  cp "$suite/selector.yaml" "$name/old.yaml"
  sed 's/"3600"/"3601"/' "$name/old.yaml" > "$name/new.yaml"
done
sed 's|io/name: app,|io/name: app-ltb,|g' unchanged/new.yaml > openldap/new.yaml
