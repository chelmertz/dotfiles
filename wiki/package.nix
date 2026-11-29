# Package expression for wiki, wired in from nix/hosts/tau/wiki.nix. The
# tests run in checkPhase, so a failing test fails the system build.
#
# Built with crane in two derivations: the dependencies (tokio, hyper, rustls,
# release and test profiles) from Cargo.toml and Cargo.lock alone, then the
# wiki crate on top. A change under src/ or tests/ reuses the first from the
# store and recompiles only the wiki crate; a Cargo.lock change rebuilds both.
{
  lib,
  craneLib,
  makeWrapper,
  git,
  gitleaks,
}:

let
  common = {
    pname = "wiki";
    version = "0.1.0";
    inherit src;
    strictDeps = true;
  };
  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./Cargo.toml
      ./Cargo.lock
      ./src
      ./tests
      # types.rs pins the command name this script starts runs under.
      ./jail-check.sh
    ];
  };
in
craneLib.buildPackage (
  common
  // {
    cargoArtifacts = craneLib.buildDepsOnly common;

    # The ingest tests build real git repositories and run the real gitleaks.
    nativeCheckInputs = [
      git
      gitleaks
    ];
    nativeBuildInputs = [ makeWrapper ];

    # `wiki ingest` forks git and gitleaks: the pinned ones come first, since
    # the commit's isolation and the secret scan depend on their behaviour.
    postInstall = ''
      wrapProgram $out/bin/wiki --prefix PATH : ${
        lib.makeBinPath [
          git
          gitleaks
        ]
      }
    '';

    meta = {
      description = "Agent-maintained wiki: token-holding proxy and root starter for jailed ingest runs";
      mainProgram = "wiki";
      platforms = lib.platforms.linux;
    };
  }
)
