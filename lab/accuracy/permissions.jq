.postgresPermissions[0] |= (
  .subject = ($name + "/Pod/db/app/db")
  | if $storage == "hostPath" then .fsGroupHandling = "unchanged"
    elif $storage == "local" or $storage == "local-path" then .fsGroupHandling = "kubelet"
    else error("unreviewed storage") end
  | if $storage == "local" then .rootGroup = 70 | .rootMode = "2770" else . end
)
