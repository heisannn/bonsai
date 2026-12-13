{
  pkgs,
  lib,
  config,
  ...
}:
let
  pgPort = config.processes.postgres.ports.main.value;
  redisPort = config.processes.redis.ports.main.value;
  banchoPort = config.processes.bancho.ports.http.value;
  osuPort = config.processes.osu.ports.http.value;
  beatmapsPort = config.processes.beatmaps.ports.http.value;
  avatarsPort = config.processes.avatars.ports.http.value;
  assetsPort = config.processes.assets.ports.http.value;
  apiPort = config.processes.api.ports.http.value;
  proxyHttpPort = config.processes.proxy.ports.http.value;
  proxyHttpsPort = config.processes.proxy.ports.https.value;
  webPort = config.processes.web.ports.http.value;

  localRedisUrl = "redis://127.0.0.1:${toString redisPort}/0";

  localCertHelpers = ''
    local_cert="$DEVENV_ROOT/deploy/.tls/server.pem"
    local_key="$DEVENV_ROOT/deploy/.tls/server-key.pem"
    has_local_cert() {
      [ -r "$local_cert" ] && [ -r "$local_key" ]
    }
    resolve_domain() {
      if [ -z "''${DOMAIN:-}" ]; then
        if has_local_cert; then
          export DOMAIN=bonsai.test
        else
          export DOMAIN=localhost
        fi
      fi
    }
  '';

  mkGoService =
    {
      name,
      port,
      after ? [ ],
      needsDataDir ? false,
      needsDomain ? false,
      needsRedis ? false,
      extraExec ? "",
      extraEnv ? { },
    }:
    {
      ports.http.allocate = port;
      env = {
        LISTEN_ADDR = "127.0.0.1:${toString config.processes.${name}.ports.http.value}";
      }
      // extraEnv;
      inherit after;
      exec = ''
        set -euo pipefail
        export LOG_FORMAT="''${LOG_FORMAT:-text}"
        ${lib.optionalString needsRedis ''export REDIS_URL="''${REDIS_URL:-${localRedisUrl}}"''}
        ${lib.optionalString needsDataDir ''
          export DATA_DIR="''${DATA_DIR:-$DEVENV_STATE/bonsai-data}"
          mkdir -p "$DATA_DIR"
        ''}
        ${lib.optionalString needsDomain ''
          ${localCertHelpers}
          resolve_domain
        ''}
        ${extraExec}
        exec go run ./cmd/${name}
      '';
      ready = {
        http.get = {
          host = "127.0.0.1";
          port = config.processes.${name}.ports.http.value;
          path = "/healthz";
        };
        initial_delay = 1;
        period = 2;
        probe_timeout = 2;
        failure_threshold = 30;
      };
      shutdown.grace = 15;
      watch = {
        paths = [
          ./cmd
          ./internal
          ./db
        ];
        extensions = [
          "go"
          "sql"
        ];
      };
    };

  startProxy = pkgs.writeShellScript "start-bonsai-proxy" ''
    set -euo pipefail
    ${localCertHelpers}
    resolve_domain

    export BANCHO_UPSTREAM="127.0.0.1:${toString banchoPort}"
    export OSU_UPSTREAM="127.0.0.1:${toString osuPort}"
    export BEATMAPS_UPSTREAM="127.0.0.1:${toString beatmapsPort}"
    export AVATARS_UPSTREAM="127.0.0.1:${toString avatarsPort}"
    export ASSETS_UPSTREAM="127.0.0.1:${toString assetsPort}"
    export API_UPSTREAM="127.0.0.1:${toString apiPort}"

    caddyfile="$DEVENV_RUNTIME/Caddyfile"
    cat > "$caddyfile" <<EOF
    {
      auto_https off
      admin off
    }

    import "$DEVENV_ROOT/deploy/Caddyfile.routes"

    http://:${toString proxyHttpPort} {
      bind 127.0.0.1
      import routes
    }
    EOF

    https_enabled=false
    if has_local_cert && [ "$DOMAIN" = "bonsai.test" ]; then
      https_enabled=true
      cat >> "$caddyfile" <<EOF

    https://*.bonsai.test:${toString proxyHttpsPort} {
      bind 127.0.0.1
      tls "$local_cert" "$local_key"
      import routes
    }
    EOF
    fi

    if [ "$https_enabled" = "true" ]; then
      if [ "${toString proxyHttpPort}" != "8080" ] || [ "${toString proxyHttpsPort}" != "8443" ]; then
        echo "warning: proxy listening on http=127.0.0.1:${toString proxyHttpPort}, https=127.0.0.1:${toString proxyHttpsPort} (not 8080/8443); deploy/local-ports.sh forwards 80->8080 and 443->8443. Stop conflicting services or run 'devenv up --strict-ports'." >&2
      fi
    elif [ "${toString proxyHttpPort}" != "8080" ]; then
      echo "warning: proxy listening on http=127.0.0.1:${toString proxyHttpPort} (not 8080); stop conflicting services or run 'devenv up --strict-ports'." >&2
    fi

    export XDG_DATA_HOME="$DEVENV_STATE/caddy/data"
    export XDG_CONFIG_HOME="$DEVENV_STATE/caddy/config"
    exec ${pkgs.caddy}/bin/caddy run --config "$caddyfile" --adapter caddyfile
  '';
in
{
  dotenv.enable = true;

  packages = with pkgs; [
    caddy
    go_1_27
    hk
    nodejs
    pnpm
  ];

  # Use mkOptionDefault so dotenv (mkDefault) can still override without module conflict.
  # Keep REDIS_URL and LOG_FORMAT scoped to devenv processes/scripts so `docker compose`
  # run inside `devenv shell` does not inherit host loopback settings.
  env = {
    DATABASE_URL = lib.mkOptionDefault "postgres://bonsai:bonsai@127.0.0.1:${toString pgPort}/bonsai?sslmode=disable";
    DATA_DIR = lib.mkOptionDefault "${config.env.DEVENV_STATE}/bonsai-data";
  };

  services.postgres = {
    enable = true;
    package = pkgs.postgresql_19;
    listen_addresses = "127.0.0.1";
    initialDatabases = [
      {
        name = "bonsai";
        user = "bonsai";
        pass = "bonsai";
      }
    ];
  };

  services.redis.enable = true;

  tasks."bonsai:web-install" = {
    exec = ''pnpm --dir "$DEVENV_ROOT/web" install --frozen-lockfile'';
    status = ''[ -d "$DEVENV_ROOT/web/node_modules" ] && [ ! "$DEVENV_ROOT/web/pnpm-lock.yaml" -nt "$DEVENV_ROOT/web/node_modules" ]'';
    before = [ "devenv:processes:web" ];
  };

  processes = {
    bancho = mkGoService {
      name = "bancho";
      port = 18081;
      needsDataDir = true;
      needsDomain = true;
      needsRedis = true;
      after = [
        "devenv:processes:postgres"
        "devenv:processes:redis"
      ];
    };

    osu = mkGoService {
      name = "osu";
      port = 18082;
      needsDataDir = true;
      needsDomain = true;
      needsRedis = true;
      after = [
        "devenv:processes:postgres"
        "devenv:processes:redis"
      ];
    };

    beatmaps = mkGoService {
      name = "beatmaps";
      port = 18083;
    };

    avatars = mkGoService {
      name = "avatars";
      port = 18084;
      needsDataDir = true;
      after = [ "devenv:processes:postgres" ];
    };

    assets = mkGoService {
      name = "assets";
      port = 18085;
      needsDataDir = true;
    };

    api = mkGoService {
      name = "api";
      port = 18086;
      needsDataDir = true;
      needsDomain = true;
      needsRedis = true;
      after = [
        "devenv:processes:postgres"
        "devenv:processes:redis"
        "devenv:processes:bancho"
      ];
      extraExec = ''
        export CORS_ORIGINS="''${CORS_ORIGINS:-http://localhost:${toString webPort}}"
      '';
      extraEnv = {
        BANCHO_INTERNAL_URL = "http://127.0.0.1:${toString banchoPort}";
      };
    };

    proxy = {
      ports = {
        http.allocate = 8080;
        https.allocate = 8443;
      };
      after = [
        "devenv:processes:bancho@started"
        "devenv:processes:osu@started"
        "devenv:processes:beatmaps@started"
        "devenv:processes:avatars@started"
        "devenv:processes:assets@started"
        "devenv:processes:api@started"
      ];
      exec = "${startProxy}";
      ready = {
        exec = "${pkgs.curl}/bin/curl -s -o /dev/null http://127.0.0.1:${toString proxyHttpPort}/";
        initial_delay = 1;
        period = 2;
        probe_timeout = 2;
        failure_threshold = 15;
      };
    };

    web = {
      ports.http.allocate = 5173;
      after = [
        "devenv:processes:api@started"
        "devenv:processes:osu@started"
      ];
      exec = ''
        set -euo pipefail
        export BONSAI_API_URL="''${BONSAI_API_URL:-http://127.0.0.1:${toString apiPort}}"
        export BONSAI_OSU_URL="''${BONSAI_OSU_URL:-http://127.0.0.1:${toString osuPort}}"
        exec pnpm --dir "$DEVENV_ROOT/web" dev --port "${toString webPort}" --strictPort
      '';
      ready = {
        exec = "${pkgs.curl}/bin/curl -sf -o /dev/null http://localhost:${toString webPort}/";
        initial_delay = 1;
        period = 2;
        probe_timeout = 2;
        failure_threshold = 15;
      };
    };
  };

  scripts = {
    redocly.exec = ''
      exec pnpm --package=@redocly/cli@2.89.0 dlx redocly "$@"
    '';
    recalc.exec = ''
      set -euo pipefail
      export REDIS_URL="''${REDIS_URL:-${localRedisUrl}}"
      export LOG_FORMAT="''${LOG_FORMAT:-text}"
      cd "$DEVENV_ROOT"
      exec go run ./cmd/recalc "$@"
    '';
  };
}
