.spec.containers[0].env |= map(select(.name != "MIGRATION"))
| .spec.terminationGracePeriodSeconds = 15
| if $startup == "seed" then .
  else
    if $group == "none" then del(.spec.securityContext.fsGroup)
    else .spec.securityContext.fsGroup = ($group | tonumber) end
    | if $policy != "default" then .spec.securityContext.fsGroupChangePolicy = $policy else . end
    | .spec.initContainers = [(.spec.containers[0]
      | .name = "inspect" | .command = ["stat","-c","%a:%u:%g","/data/pg"]
      | .volumeMounts[0].readOnly = true)]
    | .spec.containers[0] |= (
      .args = ["-c","listen_addresses=","-k","/tmp"]
      | if $startup == "direct" then .command = ["postgres"]
        elif $startup == "entrypoint" then del(.command) | .args = ["postgres"] + .args
        else error("unknown startup") end)
  end
