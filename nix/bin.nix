{ pkgs, lib, ... }:
let
  # python3 is in this closure but deliberately not on PATH, so a
  # `#!/usr/bin/env python3` shebang never resolves and the script cannot start
  # at all - no output, just an exec failure. Pin the interpreter to the store
  # at build time, the same way obsidian.nix pins its poller's ExecStart.
  #
  # Found 2026-09-11: every python script installed here was unrunnable,
  # including claude-sign-comments-hook, so nothing had enforced the --claude
  # signature on gh comments since it was added on 2026-09-08. The symptom was
  # a PreToolUse hook error on every Bash call, which reads as noise.
  pyBin = py: src: pkgs.runCommand (builtins.baseNameOf src) { } ''
    substitute ${src} $out \
      --replace-fail '#!/usr/bin/env python3' '#!${py}/bin/python3'
    chmod +x $out
  '';
  # wrapBin gives a script its own runtime dependencies, so a systemd unit that
  # runs it needs no Environment=PATH. That is the fix DECISIONS.md records for
  # a class that has broken four units: a PATH pinned in a unit file is a
  # dependency list kept where the script's author never looks, and it drifts
  # every time the script grows a new fork site. --suffix, not --prefix, so an
  # interactive session's own PATH still wins and this is only the fallback -
  # which is exactly the case a unit with no PATH hits.
  wrapBin =
    { name, src, deps }:
    pkgs.runCommand name { nativeBuildInputs = [ pkgs.makeWrapper ]; } ''
      mkdir -p $out/bin
      cp ${src} $out/bin/${name}
      chmod +x $out/bin/${name}
      wrapProgram $out/bin/${name} --suffix PATH : ${lib.makeBinPath deps}
    '';

  py = pyBin pkgs.python3;
in
{
  home.file = {
    ".local/bin/autorandr-learn" = {
      source = ../bin/autorandr-learn;
      executable = true;
    };

    ".local/bin/autorandr-dpi" = {
      source = ../bin/autorandr-dpi;
      executable = true;
    };

    ".local/bin/autotag.py" = {
      source = py ../bin/autotag.py;
      executable = true;
    };

    ".local/bin/battery" = {
      source = ../bin/battery;
      executable = true;
    };

    ".local/bin/bgstart" = {
      source = ../bin/bgstart;
      executable = true;
    };

    ".local/bin/bright" = {
      source = ../bin/bright;
      executable = true;
    };

    ".local/bin/capped" = {
      source = ../bin/capped;
      executable = true;
    };

    ".local/bin/calc" = {
      source = ../bin/calc;
      executable = true;
    };

    ".local/bin/changelog.sh" = {
      source = ../bin/changelog.sh;
      executable = true;
    };

    ".local/bin/color-scheme" = {
      source = ../bin/color-scheme;
      executable = true;
    };

    ".local/bin/term-here" = {
      source = ../bin/term-here;
      executable = true;
    };

    ".local/bin/set-wallpaper" = {
      source = ../bin/set-wallpaper;
      executable = true;
    };

    # Keeps wee-slack's Slack sessions (one per workspace) valid, pushing fresh
    # tokens in through weechat's fifo. Needs openssl + secret-tool + sqlite
    # for the rare cookie re-decrypt and notify-send for the slow path; none are
    # guaranteed on PATH when run from the i3-launched `wee`, so pin them here.
    ".local/bin/slack-session-ensure" = {
      source = "${wrapBin {
        name = "slack-session-ensure";
        src = py ../bin/slack-session-ensure;
        deps = [
          pkgs.libnotify
          pkgs.libsecret
          pkgs.openssl
          pkgs.sqlite
        ];
      }}/bin/slack-session-ensure";
      executable = true;
    };

    ".local/bin/sync-app-settings" = {
      source = ../bin/sync-app-settings;
      executable = true;
    };

    # Run by the http-monitor systemd unit, which pins no PATH.
    ".local/bin/http-monitor.sh" = {
      source = "${wrapBin {
        name = "http-monitor.sh";
        src = ../bin/http-monitor.sh;
        deps = [
          pkgs.bash
          pkgs.coreutils
          pkgs.curl
          pkgs.bind.dnsutils
          pkgs.gawk
          pkgs.iproute2
          pkgs.iputils
          pkgs.mtr
        ];
      }}/bin/http-monitor.sh";
      executable = true;
    };

    ".local/bin/i3blocks_bluetooth.sh" = {
      source = ../bin/i3blocks_bluetooth.sh;
      executable = true;
    };

    ".local/bin/i3blocks_wttr.sh" = {
      source = ../bin/i3blocks_wttr.sh;
      executable = true;
    };

    ".local/bin/i3blocks_colorscheme.sh" = {
      source = ../bin/i3blocks_colorscheme.sh;
      executable = true;
    };

    ".local/bin/d" = {
      source = ../bin/d;
      executable = true;
    };

    ".local/bin/nix-bump" = {
      source = ../bin/nix-bump;
      executable = true;
    };

    ".local/bin/md2html" = {
      source = ../bin/md2html;
      executable = true;
    };

    ".local/bin/mdpreview" = {
      source = ../bin/mdpreview;
      executable = true;
    };

    ".local/bin/datedate" = {
      source = ../bin/datedate;
      executable = true;
    };

    ".local/bin/difft-auto" = {
      source = ../bin/difft-auto;
      executable = true;
    };

    ".local/bin/debug" = {
      source = ../bin/debug;
      executable = true;
    };

    ".local/bin/doodle_elvaco.py" = {
      source = py ../bin/doodle_elvaco.py;
      executable = true;
    };

    ".local/bin/fire" = {
      source = ../bin/fire;
      executable = true;
    };

    ".local/bin/flamegraph.pl" = {
      source = ../bin/flamegraph.pl;
      executable = true;
    };

    ".local/bin/focus_emacs.sh" = {
      source = ../bin/focus_emacs.sh;
      executable = true;
    };

    ".local/bin/format-bytes" = {
      source = ../bin/format-bytes;
      executable = true;
    };

    ".local/bin/format-seconds-to-time" = {
      source = ../bin/format-seconds-to-time;
      executable = true;
    };

    ".local/bin/format-thousands" = {
      source = ../bin/format-thousands;
      executable = true;
    };

    ".local/bin/git-spinoff" = {
      source = ../bin/git-spinoff;
      executable = true;
    };

    ".local/bin/go-deps" = {
      source = ../bin/go-deps;
      executable = true;
    };

    ".local/bin/http_status" = {
      source = ../bin/http_status;
      executable = true;
    };

    ".local/bin/i3blocks_date.sh" = {
      source = ../bin/i3blocks_date.sh;
      executable = true;
    };

    ".local/bin/i3blocks_prometheus" = {
      source = ../bin/i3blocks_prometheus;
      executable = true;
    };

    # Run by the prom-system-health systemd unit, which pins no PATH.
    ".local/bin/prom-system-health" = {
      source = "${wrapBin {
        name = "prom-system-health";
        src = ../bin/prom-system-health;
        deps = [
          pkgs.coreutils
          pkgs.gh
          pkgs.curl
          pkgs.gnugrep
          pkgs.systemd
        ];
      }}/bin/prom-system-health";
      executable = true;
    };

    ".local/bin/i3blocks_redshift.sh" = {
      source = ../bin/i3blocks_redshift.sh;
      executable = true;
    };

    ".local/bin/i3blocks_screenlayout.sh" = {
      source = ../bin/i3blocks_screenlayout.sh;
      executable = true;
    };

    ".local/bin/i3blocks_ytmusic.sh" = {
      source = ../bin/i3blocks_ytmusic.sh;
      executable = true;
    };

    ".local/bin/focus-or-return" = {
      source = ../bin/focus-or-return;
      executable = true;
    };

    ".local/bin/indentify.js" = {
      source = ../bin/indentify.js;
      executable = true;
    };

    ".local/bin/jitter" = {
      source = py ../bin/jitter;
      executable = true;
    };

    ".local/bin/json_format.py" = {
      source = py ../bin/json_format.py;
      executable = true;
    };

    ".local/bin/mute_mp4" = {
      source = ../bin/mute_mp4;
      executable = true;
    };

    ".local/bin/pbcopy" = {
      source = ../bin/pbcopy;
      executable = true;
    };

    ".local/bin/pbpaste" = {
      source = ../bin/pbpaste;
      executable = true;
    };

    ".local/bin/pdftitle" = {
      source = ../bin/pdftitle;
      executable = true;
    };

    ".local/bin/prose-check" = {
      source = ../bin/prose-check;
      executable = true;
    };

    ".local/bin/qt_to_mp4" = {
      source = ../bin/qt_to_mp4;
      executable = true;
    };

    ".local/bin/random_quote.sh" = {
      source = ../bin/random_quote.sh;
      executable = true;
    };

    ".local/bin/rd" = {
      source = ../bin/rd;
      executable = true;
    };

    ".local/bin/reconnect-monitor" = {
      source = ../bin/reconnect-monitor;
      executable = true;
    };

    ".local/bin/record_screen" = {
      source = ../bin/record_screen;
      executable = true;
    };

    ".local/bin/i3blocks_recording.sh" = {
      source = ../bin/i3blocks_recording.sh;
      executable = true;
    };

    ".local/bin/i3blocks_keylog.sh" = {
      source = ../bin/i3blocks_keylog.sh;
      executable = true;
    };

    ".local/bin/lock-screen" = {
      source = "${wrapBin {
        name = "lock-screen";
        src = ../bin/lock-screen;
        deps = [ pkgs.bash pkgs.coreutils pkgs.gnugrep pkgs.i3lock-color pkgs.xorg.xset pkgs.autorandr ];
      }}/bin/lock-screen";
      executable = true;
    };
    ".local/bin/rofi_power.sh" = {
      source = ../bin/rofi_power.sh;
      executable = true;
    };

    ".local/bin/rofi.sh" = {
      source = ../bin/rofi.sh;
      executable = true;
    };

    ".local/bin/rofimoji_copy.sh" = {
      source = ../bin/rofimoji_copy.sh;
      executable = true;
    };

    ".local/bin/rofi_timer.sh" = {
      source = ../bin/rofi_timer.sh;
      executable = true;
    };

    ".local/bin/rofi_uni.sh" = {
      source = ../bin/rofi_uni.sh;
      executable = true;
    };

    ".local/bin/ror.py" = {
      source = py ../bin/ror.py;
      executable = true;
    };

    ".local/bin/screenshot_edit.sh" = {
      source = ../bin/screenshot_edit.sh;
      executable = true;
    };

    ".local/bin/settings_rofi.sh" = {
      source = ../bin/settings_rofi.sh;
      executable = true;
    };

    ".local/bin/stackcollapse-perf.pl" = {
      source = ../bin/stackcollapse-perf.pl;
      executable = true;
    };

    ".local/bin/switch_application_window.sh" = {
      source = ../bin/switch_application_window.sh;
      executable = true;
    };

    ".local/bin/text-to-opml.py" = {
      source = py ../bin/text-to-opml.py;
      executable = true;
    };

    ".local/bin/til.sh" = {
      source = ../bin/til.sh;
      executable = true;
    };

    ".local/bin/todo" = {
      source = ../bin/todo;
      executable = true;
    };

    ".local/bin/todo.sh" = {
      source = ../bin/todo.sh;
      executable = true;
    };

    ".local/bin/toggle-gvim-scratchpad" = {
      source = ../bin/toggle-gvim-scratchpad;
      executable = true;
    };

    # Run by the obsidian-poll systemd unit, which pins no PATH. Wrapped on top
    # of the python-shebang pin, so the unit must exec this file directly
    # rather than passing it to a python3 - the wrapper is a shell script and
    # the real python lives beside it.
    ".local/bin/obsidian-poll" = {
      source = "${wrapBin {
        name = "obsidian-poll";
        src = py ../bin/obsidian-poll;
        deps = [
          pkgs.gh
          pkgs.git
          pkgs.findutils
          pkgs.coreutils
        ];
      }}/bin/obsidian-poll";
      executable = true;
    };

    ".local/bin/claude-diary-hook" = {
      source = ../bin/claude-diary-hook;
      executable = true;
    };

    ".local/bin/claude-diary" = {
      source = py ../bin/claude-diary;
      executable = true;
    };

    # The dotfiles clone is public and carries the public half of
    # ~/.claude/CLAUDE.md, which both the user and Claude edit. The push is
    # where content becomes public and the only point every editing path
    # passes through.
    "code/github/chelmertz/dotfiles/.git/hooks/pre-push" = {
      source = ../bin/git-secrets-pre-push;
      executable = true;
    };

    ".local/bin/p-workspace-commit" = {
      source = ../bin/p-workspace-commit;
      executable = true;
    };

    ".local/bin/claude-terse-git-hook" = {
      source = ../bin/claude-terse-git-hook;
      executable = true;
    };

    ".local/bin/claude-sign-comments-hook" = {
      source = py ../bin/claude-sign-comments-hook;
      executable = true;
    };


    ".local/bin/claude-pr-status-hook" = {
      source = py ../bin/claude-pr-status-hook;
      executable = true;
    };

    ".local/bin/claude-no-poll-hook" = {
      source = py ../bin/claude-no-poll-hook;
      executable = true;
    };

    ".local/bin/claude-capped-hook" = {
      source = py ../bin/claude-capped-hook;
      executable = true;
    };

    ".local/bin/claude-security-gate-hook" = {
      source = py ../bin/claude-security-gate-hook;
      executable = true;
    };

    ".local/bin/toggle-obsidian-scratchpad" = {
      source = ../bin/toggle-obsidian-scratchpad;
      executable = true;
    };

    ".local/bin/turn_off_caps" = {
      source = py ../bin/turn_off_caps;
      executable = true;
    };

    ".local/bin/uses" = {
      source = ../bin/uses;
      executable = true;
    };

    ".local/bin/uuid" = {
      source = ../bin/uuid;
      executable = true;
    };

    # Entrypoint for Slack-over-weechat: applies wee-slack tuning and keybinds,
    # forks slack-session-ensure, then execs weechat. Bound to F9 in i3.
    ".local/bin/wee" = {
      source = ../bin/wee;
      executable = true;
    };

    # The xdg handler for wee:// links (the message menu's L): opens the
    # message in the running wee.
    ".local/bin/wee-open" = {
      source = "${wrapBin {
        name = "wee-open";
        src = py ../bin/wee-open;
        deps = [
          pkgs.i3
          pkgs.libnotify
        ];
      }}/bin/wee-open";
      executable = true;
    };

    ".local/bin/worked.sh" = {
      source = ../bin/worked.sh;
      executable = true;
    };

    ".local/bin/youtube-mp3" = {
      source = ../bin/youtube-mp3;
      executable = true;
    };

    ".local/bin/ytmusic" = {
      source = ../bin/ytmusic;
      executable = true;
    };

    # Exercism session manager. Existed only in ~/.local/bin on gamma until
    # 2026-09-12, versioned nowhere, and would have gone back to the employer
    # with the laptop. Reads its API token from ~/.config/exercism/user.json,
    # so nothing secret lands in this public repo.
    ".local/bin/xx" = {
      source = ../bin/xx;
      executable = true;
    };
  };
}
