{
  description = "Home Manager configuration";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    # The system layer follows stable, as mediabox does. Unfree GUI apps are
    # not on cache.nixos.org and rebuild locally on every bump, the same
    # reason the overlay below takes vscode from here.
    nixpkgs-stable.url = "github:nixos/nixpkgs/nixos-26.05";
    # ghostty 1.4.0 fixes the OSC 9;4 progress bar that kept every window
    # animating after it was cleared. The bump merged to master 2026-10-27,
    # ahead of nixos-unstable; drop this input and its overlay once unstable
    # ships 1.4.0.
    nixpkgs-ghostty.url = "github:nixos/nixpkgs/6b9287bf90bf1cdd453fe2e17c88ecb9204057e7";
    disko = {
      url = "github:nix-community/disko";
      inputs.nixpkgs.follows = "nixpkgs-stable";
    };
    nixos-hardware = {
      url = "github:NixOS/nixos-hardware";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    home-manager = {
      url = "github:nix-community/home-manager";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # Without these follows each input locks its own nixpkgs, so the lock carried
    # five revisions and every bump refetched ~200M of source tree per extra copy.
    claude-code = {
      url = "github:sadjow/claude-code-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # The wiki's jailed agent runs this claude-code, pinned by revision so a
    # lock bump cannot move it: the wiki proxy's allowlists (betas, headers,
    # body keys) were captured from 2.1.325 and are held by its tests. Moving
    # it means re-capturing that traffic and updating wiki/policy.go first.
    claude-code-wiki = {
      url = "github:sadjow/claude-code-nix/2c0782ecf4d07e4395cb56b33555fa4eb30f6784";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # Builds wiki/ with its dependencies in a derivation of their own, so a
    # change to the wiki's code recompiles only the wiki crate. No nixpkgs
    # input to follow: crane takes pkgs from the caller (mkLib).
    crane.url = "github:ipetkov/crane";
    elly = {
      url = "github:chelmertz/elly";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    serve = {
      url = "github:chelmertz/serve";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # Over ssh rather than the github: shorthand, because the repository is
    # private. The GitHub token in ~/.config/nix/access-tokens.conf is not
    # relied on for that (it may be missing on a fresh machine or expire); the
    # ssh key nix already uses for git is the credential that works.
    sift = {
      url = "git+ssh://git@github.com/chelmertz/sift";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # Terminal Markdown viewer (`mdd`), not in nixpkgs. Pinned to a release tag,
    # so `nix flake update` leaves it alone; edit the tag to upgrade.
    mddog = {
      url = "github:qu8n/mddog/v2.1.0";
      inputs.nixpkgs.follows = "nixpkgs";
      # Only used for Intel Macs; follows so the lock carries no extra nixpkgs.
      inputs.nixpkgs-26_05-darwin.follows = "nixpkgs";
    };
    # For outline-edit (edit notes.helmertz.com documents in neovim). Private, so ssh
    # like sift. Deliberately no nixpkgs follows: the tool must be built against the
    # exact Outline package the VPS runs, which the vps flake's own pin decides, and it
    # refuses to run when the two differ. After an Outline bump is deployed, run
    # `nix flake update vps` here.
    vps.url = "git+ssh://git@github.com/chelmertz/vps";
    # What this public repo needs but must not publish: work names, the work
    # email address, ~/.claude/CLAUDE.md. Not a flake, just files; modules get
    # it as the `private-dotfiles` argument. Missing or unreachable fails the
    # build, which is the point. After pushing a change there, run
    # `nix flake update private-dotfiles`.
    private-dotfiles = {
      url = "git+ssh://git@github.com/chelmertz/private-dotfiles";
      flake = false;
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      nixpkgs-stable,
      nixpkgs-ghostty,
      home-manager,
      claude-code,
      claude-code-wiki,
      crane,
      elly,
      serve,
      sift,
      mddog,
      vps,
      private-dotfiles,
      disko,
      nixos-hardware,
      ...
    }:
    let
      system = "x86_64-linux";
      unfreeConfig = {
        allowUnfreePredicate =
          pkg:
          let
            name = pkg.pname or "";
          in
          builtins.elem name [
            "claude-code"
            # jetbrains.idea (IntelliJ IDEA Ultimate). nixpkgs moved it to
            # pkgs/by-name/in/intellij-idea on the 2026-09-26 bump and its pname
            # went from "idea" to this; the old spelling matched nothing and the
            # switch failed on an unfree refusal.
            "intellij-idea"
            "slack"
            "vscode"
            "obsidian"
            # Microsoft's web core fonts. Chromium asks for Arial, Times New
            # Roman and Courier New by name for the CSS generics; see the note
            # in fonts.nix.
            "corefonts"
          ]
          || builtins.match "vscode-extension-.*" name != null;
      };
      # pkgsStable serves unfree packages too, so it needs the same predicate.
      pkgsStable = import nixpkgs-stable {
        inherit system;
        config = unfreeConfig;
      };
      # nixos-26.05 pins 1Password 8.12.21, which writes a system unlock key it
      # cannot decrypt on the next launch ("cannot unlock keychain:
      # GcmFailedToDecrypt"), so the lock screen reports "Sys auth status
      # NotSetup" and system authentication never engages. Unstable carries
      # 8.12.32 against stable's 8.12.21 (checked 2026-09-14; the number moves
      # with the lock, so re-read it rather than trusting this line). Whether
      # that clears it is unconfirmed; if it does not, drop this override
      # rather than grow it. Its own predicate because
      # unfreeConfig above does not list 1Password — only tau's system layer does.
      pkgs1Password = import nixpkgs {
        inherit system;
        config.allowUnfreePredicate = pkg: (pkg.pname or "") == "1password";
      };
    in
    {
      homeConfigurations =
        let
          pkgs = import nixpkgs {
            inherit system;
            overlays = [
              # flameshot 14 routes capture through xdg-desktop-portal and hangs 30s on bare i3/X11
              (final: prev: { flameshot = pkgsStable.flameshot; })
              # See the nixpkgs-ghostty input.
              (final: prev: { ghostty = nixpkgs-ghostty.legacyPackages.${system}.ghostty; })
              # Unfree packages are not on cache.nixos.org (Hydra will not redistribute
              # them), so each bump downloads a vendor tarball and unpacks it locally —
              # 1.4G for vscode alone. Stable lags a release behind but rebuilds rarely.
              # vscode 1.122+ moved its bundled rg; nixpkgs' postPatch still targets the
              # old path and fails. Stable reverted 1.144 -> 1.119 on 2026-11-09, so the
              # rewrite applies by version. Drop the overrideAttrs once the master fix
              # (ripgrepPath in vscode/generic.nix) reaches nixpkgs-stable.
              (final: prev: {
                vscode = pkgsStable.vscode.overrideAttrs (old: {
                  postPatch =
                    if nixpkgs.lib.versionAtLeast old.version "1.122" then
                      builtins.replaceStrings
                        [ "resources/app/node_modules/@vscode/ripgrep/bin/rg" ]
                        [ "resources/app/node_modules.asar.unpacked/@vscode/ripgrep-universal/bin/linux-x64/rg" ]
                        old.postPatch
                    else
                      old.postPatch;
                });
              })
              # cli-helpers 2.10.0 ships 3 test_style_output tests that compare hard-coded
              # ANSI sequences and break against current pygments output.
              (final: prev: {
                pythonPackagesExtensions = prev.pythonPackagesExtensions ++ [
                  (pyfinal: pyprev: {
                    cli-helpers = pyprev.cli-helpers.overridePythonAttrs (old: {
                      disabledTests = (old.disabledTests or [ ]) ++ [
                        "test_style_output"
                        "test_style_output_with_newlines"
                        "test_style_output_custom_tokens"
                      ];
                    });
                  })
                ];
              })
              claude-code.overlays.default
              elly.overlays.default
              serve.overlays.default
              sift.overlays.default
              # With Num Lock on (i3 turns it on at login) ghostty sends PgUp/PgDn as
              # `CSI 5;129~`, which mddog 2.1.0 ignores. Drop the patch once a
              # release accepts the lock modifiers.
              (final: prev: {
                mddog = mddog.packages.${system}.mddog.overrideAttrs (old: {
                  patches = (old.patches or [ ]) ++ [ ./mddog-lock-keys.patch ];
                });
              })
              (final: prev: { outline-edit = vps.packages.${system}.outline-edit; })
            ];
            config = unfreeConfig;
          };
          mkHome =
            extraModules:
            home-manager.lib.homeManagerConfiguration {
              inherit pkgs;
              extraSpecialArgs = { inherit private-dotfiles; };
              modules = [ ./home.nix ] ++ extraModules;
            };
        in
        {
          # gamma, Ubuntu 24.04. home-manager reaches "ch" only after
          # "ch@<hostname>" misses, so this is the fallback for any host
          # without an entry of its own.
          "ch" = mkHome [ ];
          # tau, NixOS. This hostname must equal networking.hostName in
          # hosts/tau/configuration.nix, or the lookup falls through to "ch"
          # and applies the Ubuntu variant.
          "ch@tau" = mkHome [ { dotfiles.nixos = true; } ];
        };

      # `nix flake check` runs these. There is no CI in this repo yet, so they
      # only fail where someone runs them; wiring them to a workflow is the
      # obvious follow-up.
      checks.${system} =
        let
          pkgs = nixpkgs.legacyPackages.${system};
          homeFiles = builtins.attrNames self.homeConfigurations."ch@tau".config.home.file;
          localBin = builtins.filter (n: builtins.match "\\.local/bin/.*" n != null) homeFiles;
          declared = pkgs.writeText "declared-helpers" (
            builtins.concatStringsSep "\n" (map builtins.baseNameOf localBin)
          );
        in
        {
          # i3 and i3blocks call the scripts in bin/ by name. Three separate
          # fixes to the PATH that finds them looked like they had failed,
          # because each was applied to a system generation that was never
          # registered and so did not survive the next reboot. Both halves are
          # pinned here: every helper the configs call is installed, and the
          # PATH entry that finds them is declared.
          # The colour-scheme toggle spans two pieces of host configuration and
          # both failed silently for a week: the GSettings write went to a
          # memory backend for want of dconf's GIO module, and there was no
          # portal on the bus for ghostty to hear the result. Neither shows up
          # as an error anywhere, so assert them.
          color-scheme-plumbing =
            let
              tau = self.nixosConfigurations.tau.config;
            in
            assert tau.programs.dconf.enable;
            assert tau.xdg.portal.enable;
            assert nixpkgs.lib.any (p: nixpkgs.lib.hasPrefix "xdg-desktop-portal-gtk" p.name)
              tau.xdg.portal.extraPortals;
            pkgs.runCommand "color-scheme-plumbing" { } "touch $out";

          # A systemd user unit that pins Environment=PATH keeps its
          # dependency list where the program's author never looks, and it has
          # drifted four times (GOTCHAS.md has the four). The fix is to wrap
          # the program (bin.nix `wrapBin`); this check is what stops the habit
          # coming back, since exit status cannot prove a branch was not taken.
          #
          # The allowlist is every unit that genuinely cannot be wrapped, with
          # the reason. It is asserted in both directions: an unlisted pin
          # fails, and so does a listed unit that no longer pins one, so the
          # list cannot rot into a set of names nobody rechecks.
          unit-paths =
            let
              inherit (nixpkgs) lib;
              services = self.homeConfigurations."ch@tau".config.systemd.user.services;
              pinsPath =
                svc:
                let
                  env = svc.Service.Environment or null;
                in
                env != null && lib.hasInfix "PATH=" (toString env);
              pinned = lib.attrNames (lib.filterAttrs (_: pinsPath) services);
              allowed = {
                # The script lives in another repo; there is nothing of ours to wrap.
                mediabox-settings = "external script (mediaserver repo)";
                # Inline writeShellScript: the list is three lines from the fork
                # sites, so it is not kept anywhere the author misses.
                p-launcher-backup = "inline script, list is beside the forks";
                # Deliberately not store-pinned: the docker client must match the
                # host daemon, so it has to come from the system profile.
                domain-exporter = "docker client must match the host daemon";
                # home-manager's restic module writes PATH=<openssh>/bin itself so
                # restic can reach an sftp: repository; not ours to wrap.
                restic-backups-vps = "home-manager restic module pins openssh";
                restic-backups-mediabox = "home-manager restic module pins openssh";
              };
              unexpected = lib.subtractLists (lib.attrNames allowed) pinned;
              stale = lib.subtractLists pinned (lib.attrNames allowed);
            in
            assert lib.assertMsg (unexpected == [ ]) ''
              These systemd user units pin Environment=PATH and are not in the
              allowlist: ${toString unexpected}.
              Wrap the program with its own dependencies instead (bin.nix
              wrapBin), or add it to the allowlist in nix/flake.nix with the
              reason it cannot be wrapped.'';
            assert lib.assertMsg (stale == [ ]) ''
              These units are in the Environment=PATH allowlist but no longer
              pin one: ${toString stale}. Remove them from the allowlist.'';
            pkgs.runCommand "unit-paths" { } "touch $out";

          # wee (weechat + wee-slack) starts from bin/wee, with the configured
          # weechat and the local wee-slack patches, and logs no script error.
          # A bar-item NameError shipped once because nothing drew the bar;
          # checks/wee-starts.py says how this one makes sure something does.
          wee-starts =
            let
              weechat = nixpkgs.lib.findFirst (
                p: nixpkgs.lib.hasPrefix "weechat-bin-env" p.name
              ) (throw "no weechat in home.packages") self.homeConfigurations."ch@tau".config.home.packages;
            in
            pkgs.runCommand "wee-starts"
              {
                nativeBuildInputs = [
                  pkgs.python3
                  pkgs.bash
                  pkgs.coreutils
                  weechat
                ];
              }
              ''
                python3 ${./checks/wee-starts.py} ${../bin/wee} ${../weechat/slack_hints.py} ${../bin/wee-open}
                touch $out
              '';

          # The chanmon feed: what lands in it and that it survives a restart;
          # see checks/wee-feed.py.
          wee-feed =
            let
              weechat = nixpkgs.lib.findFirst (
                p: nixpkgs.lib.hasPrefix "weechat-bin-env" p.name
              ) (throw "no weechat in home.packages") self.homeConfigurations."ch@tau".config.home.packages;
            in
            pkgs.runCommand "wee-feed" { nativeBuildInputs = [ pkgs.python3 weechat ]; } ''
              python3 -I ${./checks/wee-feed.py} ${../bin/wee}
              touch $out
            '';

          # Our wee-slack patches, unit-level: the queue fast lane and recency
          # tracking; see checks/wee-slack-patches.py.
          wee-slack-patches =
            let
              weechat = nixpkgs.lib.findFirst (
                p: nixpkgs.lib.hasPrefix "weechat-bin-env" p.name
              ) (throw "no weechat in home.packages") self.homeConfigurations."ch@tau".config.home.packages;
            in
            pkgs.runCommand "wee-slack-patches" { nativeBuildInputs = [ pkgs.python3 ]; } ''
              ws=$(grep -aho '/nix/store/[a-z0-9]*-wee-slack-[^/]*/share/wee_slack.py' \
                $(readlink -f ${weechat}/bin/weechat) | head -1)
              python3 -I ${./checks/wee-slack-patches.py} $(dirname $ws)
              touch $out
            '';

          # obsidian-poll's git counting and its silence; see checks/obsidian-poll.py.
          obsidian-poll = pkgs.runCommand "obsidian-poll" { nativeBuildInputs = [ pkgs.python3 pkgs.git ]; } ''
            python3 -I ${./checks/obsidian-poll.py} ${../bin/obsidian-poll}
            touch $out
          '';

          # The Thunderbird Shift+T todo host; see checks/thunderbird-todo.py.
          thunderbird-todo = pkgs.runCommand "thunderbird-todo" { nativeBuildInputs = [ pkgs.python3 ]; } ''
            python3 -I ${./checks/thunderbird-todo.py} ${../thunderbird/obsidian-todo-host.py}
            touch $out
          '';

          i3-helpers =
            assert self.nixosConfigurations.tau.config.environment.localBinInPath;
            pkgs.runCommand "i3-helpers" { nativeBuildInputs = [ pkgs.python3 ]; } ''
              python3 ${./checks/i3-helpers.py} \
                ${../.i3/config} ${../.i3blocks.conf} ${../bin} ${declared}
              touch $out
            '';
        };

      # tau's system layer. home.nix is applied separately by home-manager,
      # which resolves "ch@tau" from networking.hostName below.
      nixosConfigurations.tau = nixpkgs-stable.lib.nixosSystem {
        inherit system;
        modules = [
          disko.nixosModules.disko
          nixos-hardware.nixosModules.lenovo-thinkpad-x1-12th-gen
          ./hosts/tau/disko.nix
          ./hosts/tau/hardware.nix
          ./hosts/tau/configuration.nix
          (import ./hosts/tau/wiki.nix {
            claudeForWiki = claude-code-wiki.packages.${system}.claude-code;
            inherit crane;
          })
          # Unfree, and each was an apt or .deb package on gamma. Named
          # individually for the same reason unfreeConfig above does it: an
          # unexpected unfree dependency should fail the build, not slip in.
          {
            nixpkgs.config.allowUnfreePredicate =
              pkg:
              builtins.elem (pkg.pname or "") [
                "1password"
                "1password-cli"
                "cursor"
                "steam"
                "steam-original"
                "steam-run"
                "steam-unwrapped"
              ];
          }
          # The app only. _1password-cli is versioned separately (2.34.0, not
          # 8.12.x) and is not involved here, so it stays on stable.
          {
            nixpkgs.overlays = [
              (final: prev: {
                inherit (pkgs1Password) _1password-gui;
              })
            ];
          }
          { system.configurationRevision = self.rev or "dirty"; }
        ];
      };
    };
}
