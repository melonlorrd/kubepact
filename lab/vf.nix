let
  run = builtins.getEnv "KUBEPACT_RUN";

  upstream = import (builtins.getEnv "VF_SELF" + "/blueprints/k3s.nix");
  isolatedK3s = {
    settings = upstream.settings // { offline = false; };
    config = args@{ pkgs, settings, lib, ... }:
      let
        base = upstream.config args;
        secure = f: if f.path != "/usr/local/lib/vf/k3s.yaml" then f else f // {
          content = builtins.toJSON (removeAttrs (builtins.fromJSON f.content) [ "token" ]);
        };
        airgap = pkgs.fetchurl {
          url = "https://github.com/k3s-io/k3s/releases/download/v1.37.0%2Bk3s1/k3s-airgap-images-arm64.tar.zst";
          hash = "sha256-s70o06IBRJJ7Jeux0lWhbOVbsFC5r15jq9G/kcCDj+U=";
        };
      in base // {
        notes = "";
        artifacts = base.artifacts // lib.optionalAttrs settings.offline {
          airgap = pkgs.runCommand "kubepact-airgap" {} ''
            mkdir -p $out
            cp ${airgap} $out/images.tar.zst
          '';
        };
        write_files = map secure base.write_files ++ [
          { path = "/usr/local/sbin/kubepact-isolate"; permissions = "0755"; content = builtins.readFile ./isolate.sh; }
        ];
        runcmd = [ [ "sh" "-ec" ''
          /usr/local/sbin/kubepact-isolate ${if settings.offline then "offline" else "pulls"}
          ${lib.optionalString settings.offline ''
            install -D -m 0600 /opt/vf/airgap/images.tar.zst /var/lib/rancher/k3s/agent/images/images.tar.zst
          ''}
          exec /usr/local/lib/vf/k3s-setup.sh
        '' ] ];
      };
  };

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
      extraConfig = {
        write-kubeconfig-mode = "0600";
        disable = [ "traefik" "servicelb" "metrics-server" "local-storage" ];
      };
    };
  };

  storageNode = node // {
    cpus = 4;
    memory = 8192;
    k3s = node.k3s // {
      extraConfig = node.k3s.extraConfig // {
        disable = [ "traefik" "servicelb" "metrics-server" ];
      };
    };
  };

  vmsOf = value: cases: map (case: { name = "kubepact-${run}-${case}"; inherit value; }) cases;
in
if run == "" then throw "KUBEPACT_RUN is empty" else {
  blueprints.k3s = isolatedK3s;
  vms = builtins.listToAttrs (
    vmsOf node [ "broken" "repaired" "unenforced" ]
    ++ vmsOf storageNode [ "nexus3" "pgadmin4" ]
    ++ vmsOf (storageNode // { k3s = storageNode.k3s // { offline = true; }; }) [ "upgrade" ]);
}
