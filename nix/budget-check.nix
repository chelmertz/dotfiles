{ pkgs, ... }:
let
  # budget-check compares the last day of the user journal (lines per
  # identifier, CPU and memory per run) and two kinds of disk use with
  # budget-check/budgets.txt. Silent within budget; one notification and a
  # failed unit when over. Its Go tests run in the package build.
  budget-check = pkgs.callPackage ../budget-check/package.nix { };
in
{
  # On PATH for `budget-check --report`, the on-demand view of every number.
  home.packages = [ budget-check ];

  systemd.user.services.budget-check = {
    Unit.Description = "budget-check: flag background jobs and disk use over budget";
    Service = {
      Type = "oneshot";
      ExecStart = pkgs.lib.getExe budget-check;
      # DOCKER_HOST is stated, not inherited: rootless docker exports it from
      # environment.extraInit, which login shells read and units do not (see
      # domain-exporter in home.nix). %t is XDG_RUNTIME_DIR.
      Environment = "DOCKER_HOST=unix://%t/docker.sock";
      CPUWeight = 20;
      IOWeight = 20;
      MemoryMax = "500M";
    };
  };

  systemd.user.timers.budget-check = {
    Unit.Description = "budget-check: daily";
    Timer = {
      # Early morning, so the notification is waiting at the start of the day
      # and the 24h window is one whole day. Persistent: a run missed while
      # the machine was off happens at the next boot.
      OnCalendar = "*-*-* 04:00:00";
      Persistent = true;
    };
    Install.WantedBy = [ "timers.target" ];
  };
}
