{ pkgs, ... }:
{
  dotenv.enable = true;

  packages = with pkgs; [
    go_1_27
    hk
    nodejs
    pnpm
  ];

  scripts.redocly.exec = ''
    exec pnpm --package=@redocly/cli@2.89.0 dlx redocly "$@"
  '';
}
