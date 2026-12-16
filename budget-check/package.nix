# Package expression for budget-check, wired in from nix/budget-check.nix.
{
  lib,
  buildGoModule,
  makeWrapper,
  systemd,
  libnotify,
}:

buildGoModule {
  pname = "budget-check";
  version = "0.1.0";

  src = ./.;

  # No dependencies outside the standard library.
  vendorHash = null;

  nativeBuildInputs = [ makeWrapper ];

  # Wrapped with what it forks (journalctl, notify-send) rather than the unit
  # pinning a PATH; see the unit-paths check in nix/flake.nix. docker is the
  # exception: the client must match the host's daemon, so it comes from the
  # system profile, as for domain-exporter. --suffix, so an interactive
  # session's own PATH still wins.
  postInstall = ''
    wrapProgram $out/bin/budget-check \
      --suffix PATH : ${
        lib.makeBinPath [
          systemd
          libnotify
        ]
      }:/run/current-system/sw/bin
  '';

  meta = {
    description = "Flag user services and disk use that exceed a checked-in budget";
    mainProgram = "budget-check";
    platforms = lib.platforms.linux;
  };
}
