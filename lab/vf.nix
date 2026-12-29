let
  run = builtins.getEnv "KUBEPACT_RUN";

  node = {
    blueprints = [ "k3s" ];
    cpus = 2;
    memory = 4096;
    mounts = [ ];
    data.size = 0;
    ip = null;
    k3s = {
      version = "v1.37.0+k3s1";
      hash = "sha256-m8LBKKWXv3wQ7kXfhE8oOCUbpTgG92c9f+okpssbapk=";
      extraConfig.disable = [ "traefik" "servicelb" "metrics-server" "local-storage" ];
    };
  };

  storageNode = node // {
    cpus = 4;
    memory = 8192;
    k3s = node.k3s // {
      extraConfig.disable = [ "traefik" "servicelb" "metrics-server" ];
    };
  };

  vmsOf = value: cases: map (case: { name = "kubepact-${run}-${case}"; inherit value; }) cases;
in
if run == "" then throw "KUBEPACT_RUN is empty" else {
  vms = builtins.listToAttrs (
    vmsOf node [ "broken" "repaired" "unenforced" ]
    ++ vmsOf storageNode [ "nexus3" "pgadmin4" ]);
}
