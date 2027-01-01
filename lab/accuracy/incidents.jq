def version($old; $next): if $candidate then $next else $old end;
def deployment($name; $version):
  {apiVersion:"apps/v1",kind:"Deployment",metadata:{name:$name},spec:{
    selector:{matchLabels:{app:$name}},
    template:{metadata:{labels:{app:$name}},spec:{
      containers:[{name:$name,image:("example.invalid/"+$name+":"+$version)}]}}}};
def stateful($name; $version):
  deployment($name; $version) | .kind="StatefulSet" | .spec.serviceName=($name+"-headless");
def persistent($name; $path):
  .spec.template.spec.containers[0].volumeMounts=[{name:"data",mountPath:$path}] |
  .spec.template.spec.volumes=[{name:"data",persistentVolumeClaim:{claimName:$name}}];
def port($port):
  .spec.template.spec.containers[0].ports=[{containerPort:$port}];
def service($name; $port):
  {apiVersion:"v1",kind:"Service",metadata:{name:$name},
   spec:{selector:{app:$name},ports:[{port:$port,targetPort:$port}]}};
def keycloak:
  ({"app.kubernetes.io/name":"keycloak","app.kubernetes.io/instance":"keycloak",
   "app.kubernetes.io/component":"keycloak"} + version({};{"app.kubernetes.io/part-of":"keycloak"})) as $labels |
  stateful("keycloak";version("26.3.2-debian-12-r0";"26.3.3-debian-12-r0")) |
  .spec.podManagementPolicy="Parallel" |
  .spec.selector.matchLabels=$labels | .spec.template.metadata.labels=$labels;
def loki:
  stateful("ingester";version("6.26.0";"6.27.0")) | .spec.replicas=4 |
  .spec.template.metadata.labels.affinity=version("loki-ingester";"loki-query-scheduler") |
  .spec.template.spec.affinity.podAntiAffinity.requiredDuringSchedulingIgnoredDuringExecution=[
    {labelSelector:{matchLabels:{affinity:"loki-ingester"}},topologyKey:"kubernetes.io/hostname"}];
def projection:
  if $case=="keycloak" then keycloak
  elif $case=="thanos" then
    (deployment("compactor";"17.3.1") | persistent("compactor";"/data")),
    {apiVersion:"v1",kind:"PersistentVolumeClaim",metadata:{name:"compactor"},
      spec:{accessModes:["ReadWriteOnce"],storageClassName:"ssd",resources:{requests:{storage:"500Gi"}}}},
    deployment("query";"17.3.1") | if .metadata.name=="query" then .spec.replicas=version(1;2) else . end
  elif $case=="clickhouse" then
    stateful("clickhouse";version("before";"25.3.2")) | persistent("records";"/bitnami/clickhouse")
  elif $case=="liquibase" then stateful("keycloak";version("24.7.4";"24.7.7"))
  elif $case=="kafka" then
    (stateful("broker";version("3.9.0-debian-12-r10";"4.0.0-debian-12-r5")) | persistent("records";"/bitnami/kafka") |
      .spec.template.spec.volumes+=[{name:"config",configMap:{name:"server"}}] |
      .spec.template.spec.containers[0].volumeMounts+=[{name:"config",mountPath:"/etc/kafka"}]),
    {apiVersion:"v1",kind:"ConfigMap",metadata:{name:"server"},data:{
      "server.properties":version("controller.quorum.voters=0@controller:9093";"controller.quorum.bootstrap.servers=controller:9093")}}
  elif $case=="sidecar" then
    deployment("grafana";version("before";"10.2.0")) |
    .spec.template.spec.initContainers=[{name:"grafana-init-sc-datasources",
      image:("example.invalid/sidecar:"+version("before";"after"))}]
  elif $case=="loki" then loki
  elif $case=="tempo" then
    (deployment("distributor";version("before";"1.30")) | port(4317)),service("distributor";4317)
  elif $case=="login" then deployment("grafana";version("before";"11.3.0"))
  elif $case=="datasource" then
    deployment("grafana";version("10.2.0";"10.3.0")) |
    .spec.template.spec.containers+=[{name:"datasources",image:("example.invalid/sidecar:"+version("before";"after"))}]
  elif $case=="events" then
    deployment("operator";version("before";"v0.86.0")) | .spec.template.spec.serviceAccountName="kps-operator"
  elif $case=="endpoints" then
    deployment("operator";"stable"),
    (if $candidate then {apiVersion:"v1",kind:"Endpoints",metadata:{name:"kube-etcd",namespace:"kube-system"},
      subsets:[{addresses:[{ip:"192.0.2.1"}],ports:[{port:12381}]}]} else empty end)
  elif $case=="webhook" then
    (deployment("operator";version("41.5.0";"42.1.0")) | port(443)),service("operator";443),
    {apiVersion:"monitoring.coreos.com/v1",kind:"PrometheusRule",metadata:{name:"etcd"},spec:{groups:[]}}
  else error("unrecognized incident") end;
[projection | tojson] | join("\n---\n")
