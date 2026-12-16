{ pkgs, ... }:
let
  # git-freshen refreshes the tracked branches of every clone under ~/code and
  # ~/p (one ls-remote per remote URL, idle clones daily), fast-forwards what
  # can be fast-forwarded and removes finished worktrees. Its package comment
  # documents the rule it keeps (no write that is not a proven fast-forward);
  # its Go tests run in the package build, so a failing test fails the switch.
  git-freshen = pkgs.callPackage ../git-freshen/package.nix { };
in
{
  # On PATH as git-freshen, so `git freshen` reaches it too.
  home.packages = [ git-freshen ];

  systemd.user.services.git-freshen = {
    Unit.Description = "git-freshen: fetch every clone, fast-forward what is safe, prune finished worktrees";
    Service = {
      Type = "oneshot";
      # No Environment=PATH: the wrapper carries what the binary forks.
      ExecStart = "${pkgs.lib.getExe git-freshen} --changes";
      # --changes keeps only the records of checkouts this run wrote to; the
      # tally on stderr still counts every status. The full per-checkout list
      # is on demand: `git-freshen --dry-run | column -t`.
      StandardOutput = "journal";
      # Background work: the desktop wins every contest for CPU and disk. The
      # memory cap mostly binds page cache - reading 260 repositories' packs
      # once charged 3-6G to this unit and pushed the desktop's cache out -
      # while the git processes themselves peak near 120M each, 8 at a time.
      # MemoryMax, not MemoryHigh: the latter throttles instead of reclaiming
      # and kills, and can park the run forever.
      CPUWeight = 20;
      IOWeight = 20;
      MemoryMax = "1500M";
      MemorySwapMax = 0;
    };
  };

  systemd.user.timers.git-freshen = {
    Unit.Description = "git-freshen: hourly";
    Timer = {
      # 5m after boot rather than immediately: the ssh agent this needs is
      # gcr-ssh-agent, and a keyring that has not been unlocked yet would turn
      # every fetch into a failure. SSH_AUTH_SOCK reaches the unit through the
      # systemd user environment, which is already how it is set here.
      OnBootSec = "5m";
      OnUnitActiveSec = "1h";
      # Each run still opens one connection per distinct remote of the clones
      # due a check (about 25 hourly, ~140 once a day); the jitter keeps
      # successive runs from arriving on the same second.
      RandomizedDelaySec = "5m";
      Persistent = true;
    };
    Install.WantedBy = [ "timers.target" ];
  };
}
