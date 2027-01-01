def change:
  if $migration=="none" then ""
  elif $migration=="rename" then "ALTER TABLE records RENAME COLUMN payload TO body"
  elif $migration=="add" then "ALTER TABLE records ADD COLUMN body text"
  else error("unknown migration") end;
{apiVersion:"v1",kind:"Pod",metadata:{name:"db"},spec:{
  restartPolicy:"Never",terminationGracePeriodSeconds:1,automountServiceAccountToken:false,
  securityContext:{runAsNonRoot:true,runAsUser:70,runAsGroup:70,fsGroup:70,seccompProfile:{type:"RuntimeDefault"}},
  containers:[{name:"db",image:("docker.io/library/postgres:"+$version+"-alpine"),
    imagePullPolicy:"Never",command:["sleep","3600"],
    securityContext:{allowPrivilegeEscalation:false,capabilities:{drop:["ALL"]}},
    volumeMounts:[{name:"records",mountPath:"/data"}],
    env:[{name:"PGDATA",value:"/data/pg"},{name:"PGHOST",value:"/tmp"},{name:"MIGRATION",value:change}]}],
  volumes:[{name:"records",persistentVolumeClaim:{claimName:$claim}}]}}
| if $ARGS.named.schema=="yes" then
    .metadata.annotations["kubepact.dev/schema-revision"] = (
      if $migration=="none" then "records-v1"
      elif $migration=="rename" then "records-rename"
      else "records-expand" end)
  else . end
