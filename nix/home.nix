{ pkgs, config, lib, ... }:
let
  # toggle off during vacation; flip back to true to re-enable the elly service
  ellyEnabled = true;
  claudeReview = pkgs.callPackage ../claude-review/package.nix { };
  # Outer corner radius shared by the dunst cards, the rofi window and picom,
  # which clips the rofi shadow to the same curve.
  cardRadius = 14;
  # Colours shared by the rofi themes, the i3 bar and the i3blocks scripts
  # (through i3blocks-color). Dunst still spells out its dark values until it
  # gets a light variant. `dim` is the bar's own: muted was darkened for the
  # block glyphs, which left an inactive workspace nearly as dark as the
  # focused one, so the workspace ramp needs a lighter grey of its own. The
  # rofi template does not use it.
  cards = {
    dark = {
      bg = "#1e1e1e"; fg = "#f2f2f2"; muted = "#8a8a8a"; border = "#292929";
      field = "#2a2a2a"; selected = "#333333"; accent = "#4a8fe7"; red = "#e5484d";
      dim = "#6a6a6a";
    };
    light = {
      bg = "#f5f5f7"; fg = "#1d1d1f"; muted = "#55555a"; border = "#d5d5da";
      field = "#e9e9ee"; selected = "#dcdce2"; accent = "#0a7aff"; red = "#d70015";
      dim = "#a0a0a6";
    };
  };
  # rofi colour theme for one scheme: the template's @name@ placeholders
  # filled from `cards`. attrNames and attrValues sort the same way.
  rofiCards = c: builtins.replaceStrings
    (map (k: "@${k}@") (builtins.attrNames c))
    (builtins.attrValues c)
    (builtins.readFile ../rofi/cards-colors.rasi);
  # The scheme-dependent half of the i3 config: window colours and the whole
  # bar block. .i3/config includes ~/.config/i3/scheme.conf, a symlink
  # bin/color-scheme points at scheme-dark.conf or scheme-light.conf before
  # reloading i3. Font Awesome Regular comes before Solid so glyphs are
  # outlines where one exists, like SF Symbols; both faces are named because
  # the Nerd Font file claims the same private-use codepoints and fontconfig
  # fallback could pick either. Groups of blocks are separated by width, not
  # rules (.i3blocks.conf). The tray goes to the laptop screen so the wide bar
  # stays monochrome; the second tray_output is the fallback when eDP-1 is off.
  # Workspaces are a three-step ramp of text, no box: focused fg, visible on
  # another output muted, everything else dim. Text alone had been failing
  # only because fg against muted is 2.27:1 in light, muted having been
  # darkened for the block glyphs; against dim it is 6.4:1. A 1px hairline was
  # tried first and dropped for reintroducing the borders the rest of the bar
  # had just given up. A fill would work too and is centred (i3bar insets the
  # button 1px top and bottom of a 25px bar); the ramp is simply quieter.
  # Urgent keeps a fill, being one of the two alarms on the bar. The other is
  # binding_mode, which had worn the same quiet field grey as an inactive
  # window: #e9e9ee on a #f5f5f7 bar, invisible against it, with statusline
  # text on top. A binding mode is not a decoration - while one is active
  # every binding outside it is unbound, so a whole keyboard goes dead with no
  # signal. It gets the urgent fill for that reason (2026-09-14, after fkey
  # mode swallowed every key and the indicator went unnoticed).
  # Unfocused windows wear a frame in the border grey rather than the
  # background, so the focused window is the only coloured one on screen and
  # gets found by hue instead of by width. The alternative was a fatter border,
  # which costs every window the pixels whether or not it is focused
  # (2026-09-14, 3px to 4px was as far as that went).
  i3scheme = c: ''
    # class                 border      background  text     indicator   child_border
    client.focused          ${c.accent} ${c.accent} #ffffff  ${c.accent} ${c.accent}
    client.focused_inactive ${c.field}  ${c.field}  ${c.fg}  ${c.field}  ${c.field}
    client.unfocused        ${c.border} ${c.border} ${c.muted} ${c.border} ${c.border}
    client.urgent           ${c.red}    ${c.red}    #ffffff  ${c.red}    ${c.red}
    client.background       ${c.bg}

    bar {
        status_command i3blocks
        position top
        font pango:Inter, Font Awesome 7 Free, Font Awesome 7 Free Solid, Font Awesome 7 Brands 11
        tray_output eDP-1
        tray_output primary
        tray_padding 4
        workspace_min_width 40
        # No `padding` here, deliberately. i3bar offsets the drawn statusline
        # by it but computes click coordinates without it, so every block's
        # clickable region sat ~24px right of its glyph: clicking the redshift
        # bulb did nothing and clicking the bluetooth icon toggled redshift.
        # Measured on i3 4.24 by screenshotting the bar, locating each glyph by
        # pixel column and clicking with xdotool. The right-edge air the
        # padding gave is now separator_block_width on the last block in
        # .i3blocks.conf, which i3bar does account for.
        colors {
            background         ${c.bg}
            statusline         ${c.fg}
            focused_workspace  ${c.bg} ${c.bg} ${c.fg}
            active_workspace   ${c.bg} ${c.bg} ${c.muted}
            inactive_workspace ${c.bg} ${c.bg} ${c.dim}
            urgent_workspace   ${c.red} ${c.red} ${c.bg}
            binding_mode       ${c.red} ${c.red} ${c.bg}
        }
    }
  '';
  # i3blocks-color fg|muted|accent|red: the hex for that role in the current
  # scheme, so block scripts never carry palette values of their own. Blocks
  # print no colour by default (the bar's statusline, fg); muted marks a toggle
  # that is off or a paused track, red an alarm. The accent stays with the
  # focused workspace and window.
  i3blocksColor = let
    cases = lib.concatStringsSep "\n" (lib.flatten (lib.mapAttrsToList
      (scheme: c: lib.mapAttrsToList (role: hex: "  ${scheme}/${role}) echo '${hex}' ;;") c)
      cards));
  in ''
    #!/bin/sh
    # Generated from `cards` in nix/home.nix. Prints the palette hex for a role
    # (fg, muted, accent, red) in the current colour scheme, for i3blocks scripts.
    case "$(gsettings get org.gnome.desktop.interface color-scheme 2>/dev/null)" in
      *prefer-light*) scheme=light ;;
      *) scheme=dark ;;
    esac
    case "$scheme/$1" in
    ${cases}
      *) echo "i3blocks-color: unknown role '$1'" >&2; exit 1 ;;
    esac
  '';
in
{
  imports = [
    ./options.nix
    ./jdk.nix
    ./rust.nix
    ./zsh.nix
    ./git.nix
    ./ssh.nix
    ./bin.nix
    ./claude.nix
    ./claude-private-skills.nix
    ./neovim.nix
    ./espanso.nix
    ./vscode.nix
    ./obsidian.nix
    ./mpv.nix
    ./mediabox.nix
    ./fonts.nix
    ./audio.nix
    ./p-launcher.nix
    ./git-freshen.nix
    ./budget-check.nix
    ./restic.nix
    ./thunderbird.nix
  ];

  xsession.windowManager.i3 = {
    enable = true;
    config = null;
    # The polkit agent renders password prompts for anything that talks to
    # polkitd (1Password system auth, GNOME Settings, mounting drives,
    # pkexec). It sits at a different path on each host and .i3/config is read
    # verbatim, so the exec is appended here rather than written there.
    extraConfig =
      builtins.readFile ../.i3/config
      + (
        if config.dotfiles.nixos then
          "exec --no-startup-id ${pkgs.polkit_gnome}/libexec/polkit-gnome-authentication-agent-1\n"
        else
          "exec --no-startup-id /usr/lib/policykit-1-gnome/polkit-gnome-authentication-agent-1\n"
      );
  };
  # i3blocks reads it at startup only; after a change, i3 must restart in
  # place (mod+shift+r) so i3bar respawns i3blocks.
  home.file.".i3blocks.conf".source = ../.i3blocks.conf;

  # weechat autoloads *.py from its data dir (XDG: ~/.local/share/weechat), not
  # ~/.config/weechat; scripts under the latter are silently never loaded.
  # slack_hints draws the shortcut bar.
  home.file.".local/share/weechat/python/autoload/slack_hints.py".source = ../weechat/slack_hints.py;
  # wee-slack turns :large_red_square: into 🟥 only with this map in its data
  # dir; without it every shortcode, in messages and bot alerts alike, stays text.
  home.file.".local/share/weechat/weemoji.json".source = "${pkgs.weechatScripts.wee-slack.src}/weemoji.json";

  home.username = "ch";
  home.homeDirectory = "/home/ch";
  home.stateVersion = "24.05";

  news.display = "silent";

  # zsh.nix puts these on PATH for interactive shells, but the graphical
  # session reads no shell rc at all, so they have to be in the session vars
  # too. Without it every bare-name call to one of these scripts from i3 or
  # rofi failed with "no such file or directory".
  home.sessionPath = [
    "$HOME/.local/bin"
    "$HOME/bin"
  ];

  home.sessionVariables = {
    TERMINAL = "ghostty";
    # NixOS exports EDITOR=nano session-wide (/etc/set-environment), and only
    # zsh overrode it, so anything i3 started got nano. These reach the X
    # session (TERMINAL above does). The profile path rather than a store path,
    # so a long-lived session keeps working after a garbage collection.
    EDITOR = "${config.home.homeDirectory}/.nix-profile/bin/nvim";
    VISUAL = "${config.home.homeDirectory}/.nix-profile/bin/nvim";
    # Private modules must not be fetched through the public proxy or checked
    # against the public sum database; without this, `go` asks proxy.golang.org
    # for a repo it cannot see and reports a 404 rather than a permission
    # error. git.nix's insteadOf rewrite then carries the fetch over SSH.
    # This lived only in an untracked ~/.config/go/env on gamma, so a new
    # machine silently lost it.
    GOPRIVATE = "github.com/matchiapp/*";
    # nixpkgs installs gsettings schemas under
    # share/gsettings-schemas/<name>/glib-2.0/schemas, one level deeper than
    # the share/glib-2.0/schemas that XDG_DATA_DIRS is searched for, so
    # `gsettings get` answers "No schemas installed" without this. Appending
    # keeps Ubuntu's /usr/share entries, which is where gamma finds them.
    XDG_DATA_DIRS = "${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}\${XDG_DATA_DIRS:+:}\${XDG_DATA_DIRS}";
    CDK_DISABLE_TELEMETRY = "1";
    # nixpkgs' rustc ships no rust-src in its sysroot, so rust-analyzer
    # cannot resolve std without being pointed at the sources.
    RUST_SRC_PATH = "${pkgs.rustPlatform.rustLibSrc}";
    # ghostty calls gtk_widget_set_cursor_from_name(widget, "text") for
    # the terminal area. The system default (DMZ-White) has no "text"
    # cursor and no Inherits= chain, so libXcursor lookup fails and GTK
    # falls back to the legacy X11 core cursor font — a thin monochrome
    # I-beam that's hard to spot. Yaru provides "text" (and inherits
    # Humanity), so the lookup resolves to a properly themed cursor.
    XCURSOR_THEME = "Yaru";
  };

  # Set the cursor theme via every channel a GTK4 / libadwaita / Xcursor
  # app might consult, since on i3 there's no gnome-settings-daemon /
  # XSETTINGS to coordinate them.
  dconf.settings = {
    "org/gnome/desktop/interface" = {
      cursor-theme = "Yaru";
      cursor-size = 24;

      # Undeclared until now, so these were GNOME's defaults: Adwaita Sans 11
      # and Adwaita Mono 11, neither of which is installed. Sans landed on
      # Inter via the alias in fonts.nix, but Mono fell through to DejaVu
      # *Sans* -- a proportional face answering every GTK request for the
      # system monospace. Firefox sizes its tab strip from font-name, so this
      # is also what keeps the chrome sane now that dpi reports the panel's
      # true 109: 9pt here is 13.6px against the 11.9px that 11pt gave at the
      # old 78. Go Mono matches the ghostty setting below.
      font-name = "Inter 9";
      document-font-name = "Inter 10";
      monospace-font-name = "Go Mono 9";
    };
    # The "drop" on a failed Ctrl+F in Firefox and similar app-level bells
    # are libcanberra event sounds (bell.oga from sound-theme-freedesktop).
    # bin/rofi_timer.sh calls paplay directly and is unaffected.
    "org/gnome/desktop/sound" = {
      event-sounds = false;
      input-feedback-sounds = false;
    };
  };
  # The X bell (XBell from any X client, e.g. ImageMagick `import`) is not a
  # GTK sound: PipeWire's x11-bell module plays it through the default sink.
  # pipewire.conf loads that module only while module.x11.bell is not false.
  xdg.configFile."pipewire/pipewire.conf.d/no-x11-bell.conf".text = ''
    context.properties = { module.x11.bell = false }
  '';
  xdg.configFile."gtk-3.0/settings.ini".text = ''
    [Settings]
    gtk-cursor-theme-name=Yaru
    gtk-cursor-theme-size=24
    gtk-font-name=Inter 9
    gtk-enable-event-sounds=0
    gtk-enable-input-feedback-sounds=0
  '';
  xdg.configFile."gtk-4.0/settings.ini".text = ''
    [Settings]
    gtk-cursor-theme-name=Yaru
    gtk-cursor-theme-size=24
    gtk-font-name=Inter 9
  '';

  # for standard packages, without any custom configuration; otherwise, remove from this list and do "program.myprogram = { enable = true; .. other options}"
  home.packages =
    # Ubuntu ships Yaru as a system package. XCURSOR_THEME and the three GTK
    # settings files above name it, so on NixOS it comes from here instead;
    # without it every "text" cursor lookup falls back to the legacy X11 I-beam.
    lib.optionals config.dotfiles.nixos [
      pkgs.yaru-theme
      # IntelliJ IDEA Ultimate, for the Groovy/Grails work in webapp. NixOS
      # only: gamma is being retired and this is a large unfree download that
      # rebuilds locally. Per-project JDKs come from direnv, not from here.
      pkgs.jetbrains.idea
      # Edit notes.helmertz.com (Outline) documents as Markdown in neovim; no
      # argument browses them in fzf. NixOS only: it carries the VPS's Outline
      # package, which is unfree and builds locally rather than from the cache.
      pkgs.outline-edit
    ]
    ++ (with pkgs; [
    acpi
    age
    arandr
    asciinema
    aws-cdk-cli
    autotools-language-server
    awscli2
    baobab
    basedpyright
    bash-language-server
    bat
    brightnessctl
    bruno
    cargo
    rustc
    rust-analyzer
    # rust-analyzer formats by calling rustfmt, so without it conform's
    # format-on-save fails in every Rust buffer. clippy is cargo's linter.
    rustfmt
    clippy
    claude-code
    # Shows images in the terminal; Ghostty speaks its graphics protocol.
    chafa
    # only for the YouTube Music app window (bin/ytmusic)
    chromium
    cloc
    copyq
    # czkawka_gui finds near-duplicate images by perceptual hash and lets each
    # group be resolved by hand before anything is deleted. The -full variant is
    # plain czkawka with ffmpeg on PATH, which is what enables the same search
    # over video; ffmpeg is declared below, but the wrapper carries it rather
    # than depending on who launched the GUI.
    czkawka-full
    delve
    dos2unix
    (symlinkJoin {
      name = "element-desktop";
      paths = [ element-desktop ];
      buildInputs = [ makeWrapper ];
      postBuild = ''
        wrapProgram $out/bin/element-desktop --add-flags "--no-sandbox"
      '';
    })
    entr
    evince
    exercism
    # Reads and writes EXIF; DateTimeOriginal is the tag Google Photos sorts by,
    # and the one missing from most of ~/sync/photos.
    exiftool
    fd
    # All present on gamma from apt and assumed by scripts here: ffmpeg by
    # qt_to_mp4, mute_mp4 and record_screen; zenity by bin/uses for its
    # dialogs; pdfinfo (poppler) by bin/pdftitle. dig and mtr are already on
    # the http-monitor unit's own PATH, but not on a shell's, and that script
    # exists to debug DNS by hand. ffmpeg-full because plain ffmpeg is built
    # without XCB and so lacks the x11grab input record_screen captures with.
    ffmpeg-full
    zenity
    poppler-utils
    dnsutils
    mtr
    ff2mpv-go
    feh
    figlet
    # MIME sniffing for bin/pbcopy, which copies images as images.
    file
    vivid
    elly
    # On PATH because review sessions run `claude-review post` and
    # `threads` from their own shell.
    claudeReview
    flameshot
    fzf
    gh
    git-filter-repo
    git-trim
    gleam
    # gleam needs an Erlang runtime; the top-level `erlang` alias is deprecated
    beamPackages.erlang
    # GNU Make, so a repo with a Makefile needs no dep of its own. Note this
    # brings make and nothing it might shell out to: there is still no gcc on
    # PATH, so a Makefile whose rules invoke a compiler fails at that rule, not
    # at make.
    gnumake
    go
    godot
    gojo
    golangci-lint
    goose
    gopls
    gotests
    gotestsum
    graphviz
    gron
    # gsettings, and the org.gnome.desktop.interface schema it reads. Ubuntu
    # supplied both through libglib2.0-bin and its GNOME session.
    #
    # Wrapped, because gsettings alone is not enough to write anything. GLib
    # reaches dconf through a GIO module found on GIO_EXTRA_MODULES, and when
    # it is not there GLib falls back to an in-process memory backend that
    # accepts every write, exits 0, and discards it. Nothing puts that variable
    # in the graphical session on either host — i3 and i3blocks start before
    # home-manager's session variables exist — so putting nix's gsettings ahead
    # of Ubuntu's on PATH is what stopped the sun/moon toggle from reaching
    # dconf, and with it the portal and the terminal. The binary carries the
    # variable rather than depending on who launched it. tau also declares
    # programs.dconf, which sets it session-wide for every other GLib app.
    (symlinkJoin {
      name = "glib-with-dconf";
      paths = [ glib ];
      buildInputs = [ makeWrapper ];
      postBuild = ''
        wrapProgram $out/bin/gsettings \
          --suffix GIO_EXTRA_MODULES : "${dconf.lib}/lib/gio/modules"
      '';
    })
    gsettings-desktop-schemas
    highlight-pointer
    html-tidy
    htop
    hurl
    hyperfine
    i3blocks
    imagemagick
    jq
    jujutsu
    kubectl
    # keylog: neovim feeds it the current filetype so reports can split usage
    # by file type. Was a `go install` binary in ~/go/bin on gamma.
    (callPackage ../keylogger/keylog.nix { })
    lazydocker
    lazygit
    # notify-send, called by seven scripts and by i3's config. gamma had it
    # from Ubuntu's libnotify-bin; the package here ships the binary in its
    # default output, but it had only ever appeared in two writeShellApplication
    # runtimeInputs, which does not put it on PATH.
    libnotify
    libreoffice
    litecli
    lnav
    mddog
    mdfried
    meld
    moreutils
    (mycli.overridePythonAttrs (old: {
      pythonRelaxDeps = (old.pythonRelaxDeps or [ ]) ++ [ "sqlglot" ];
    }))
    mermaid-cli
    navi
    nethogs
    nil
    nixfmt
    nmap
    (symlinkJoin {
      name = "obsidian";
      paths = [ obsidian ];
      buildInputs = [ makeWrapper ];
      postBuild = ''
        wrapProgram $out/bin/obsidian --add-flags "--no-sandbox --force-device-scale-factor=1.3"
      '';
    })
    nodejs_22
    openspec
    pandoc
    pastel
    pavucontrol
    # alsamixer, offered by bin/settings_rofi.sh beside pavucontrol and arandr.
    # Ubuntu had it from alsa-utils; on tau the menu entry opened a terminal
    # that died immediately. amixer and aplay come with it.
    alsa-utils
    peek
    pgcli
    php
    playerctl
    pnpm
    prometheus
    prometheus-blackbox-exporter
    prometheus-node-exporter
    # 11 scripts in bin/ are python3, including ror.py, which F2 and F7 use to
    # raise-or-run Firefox and Steam. gamma had python3 from Ubuntu, so nothing
    # here ever declared it. orgparse is the only non-stdlib import across them
    # and was a pip install on gamma, per nix/README.md.
    (python3.withPackages (ps: [ ps.orgparse ]))
    qbittorrent
    qrencode
    ripdrag
    ripgrep
    rmlint
    rofi
    rofimoji
    ruff
    runme
    serve
    rxvt-unicode
    screenkey
    shellcheck
    shfmt
    # github.com/chelmertz/sift — review a folder file by file, then act on
    # the decisions. One command, no arguments: `sift` reviews ./sift.db in
    # the directory it is run from. The overlay shadows nixpkgs' own sift, an
    # unrelated grep alternative.
    sift
    (symlinkJoin {
      name = "signal-desktop";
      paths = [ signal-desktop ];
      buildInputs = [ makeWrapper ];
      postBuild = ''
        wrapProgram $out/bin/signal-desktop --add-flags "--no-sandbox"
      '';
    })
    (symlinkJoin {
      name = "slack";
      paths = [ slack ];
      buildInputs = [ makeWrapper ];
      # Slack logs every service-worker and API-queue event to stdout, ~18k
      # lines a day into the X session's journal, and writes the same lines
      # to ~/.config/Slack/logs itself, so its stdout and stderr are dropped.
      # The .desktop file named the unwrapped binary by store path, so menu
      # launches skipped this wrapper (and --no-sandbox) entirely; it is
      # rewritten to point here.
      postBuild = ''
        wrapProgram $out/bin/slack --add-flags "--no-sandbox" --run 'exec >/dev/null 2>&1'
        desktop=$out/share/applications/slack.desktop
        src=$(readlink -f $desktop)
        rm $desktop
        sed "s|^Exec=[^ ]*/bin/slack|Exec=$out/bin/slack|" $src > $desktop
        grep -q "^Exec=$out/bin/slack" $desktop
      '';
    })
    (weechat.override {
      configure = { availablePlugins, ... }: {
        scripts = with weechatScripts; [
          # Take unread state from client.counts (what the Slack apps show)
          # instead of unread_count_display, which counts answered thread
          # replies as unread and reads 0 for some channels with new messages.
          # Also tags Slack-starred conversations (stars.list) so the buflist
          # keeps them visible. The inflight patch caps concurrent API
          # requests at 16 (uncapped, connecting forked ~400 at once) and logs
          # each one's timing. The query patch lets /query take "a b" for "a,b"
          # and reuse a known conversation when Slack returns it. The recency
          # patch keeps each buffer's newest activity in localvar slack_latest;
          # the mentions patch completes @name from the whole workspace; the
          # threads patch opens threads with unread replies at every connect;
          # the events patch logs each live message's fate to wee-events.log.
          # The upload and download patches back Ctrl+V and the menu's view;
          # the openlink patch shows what a Slack message link points at
          # (/slack openlink, for wee:// links) and leaves a thread for the
          # message it started from (/slack parent).
          # The edit patch puts one of your messages in the input for the
          # menu's E (/slack edit) and saves it on Enter. The reactions patch
          # keeps quiet when a reaction is already there (the menu's R re-adds
          # :eyes:). The files patch fetches files.info for the stubs Slack
          # Connect events carry, which upstream shows as "cannot be handled".
          # The appcards patch adds app_unfurls, which hides the cards apps
          # like GitHub add to links while website previews stay. The users
          # patch looks up senders users.list lacks (Slack Connect people) and
          # reprints the channel with their name instead of the bare id. The
          # emoji patch renders :shortcodes: in app messages' blocks, which
          # upstream left raw in the buffer and the desktop notification.
          # The order patch creates teams in slack_api_token order, so the
          # first-listed team gets the low buffer numbers /go ranks by.
          (wee-slack.overrideAttrs (o: {
            patches = (o.patches or [ ]) ++ [
              ../weechat/wee-slack-unreads.patch
              ../weechat/wee-slack-inflight.patch
              ../weechat/wee-slack-query.patch
              ../weechat/wee-slack-recency.patch
              ../weechat/wee-slack-mentions.patch
              ../weechat/wee-slack-threads.patch
              ../weechat/wee-slack-events.patch
              ../weechat/wee-slack-upload.patch
              ../weechat/wee-slack-download.patch
              ../weechat/wee-slack-openlink.patch
              ../weechat/wee-slack-edit.patch
              ../weechat/wee-slack-reactions.patch
              ../weechat/wee-slack-files.patch
              ../weechat/wee-slack-appcards.patch
              ../weechat/wee-slack-users.patch
              ../weechat/wee-slack-emoji.patch
              ../weechat/wee-slack-order.patch
            ];
          }))
          # /go drew its "Go to:" prompt only on the next redraw, and Esc on
          # an empty prompt left it drawn: on an empty input line, opening and
          # closing /go change nothing weechat would redraw for, so the screen
          # waited for a message, a timer or the next key. Signal the change
          # the way go.py already does when Tab cycles. go-people.patch adds
          # everyone in the Slack workspaces after the buffers (wee-slack's
          # slack_people info); Enter on a person opens the DM with /query.
          # "/go -people" (Ctrl+K) lists only one-to-one DMs and people.
          (weechat-go.overrideAttrs (o: {
            installPhase = o.installPhase + ''
              substituteInPlace $out/share/go.py --replace-fail \
                "weechat.buffer_set(buf, 'input', ''')" \
                "weechat.buffer_set(buf, 'input', '''); weechat.hook_signal_send('input_text_changed', weechat.WEECHAT_HOOK_SIGNAL_STRING, ''')" \
                --replace-fail \
                "weechat.buffer_set(buf, 'input_pos', str(saved_input_pos))" \
                "weechat.buffer_set(buf, 'input_pos', str(saved_input_pos)); weechat.hook_signal_send('input_text_changed', weechat.WEECHAT_HOOK_SIGNAL_STRING, ''')"
              patch $out/share/go.py < ${../weechat/go-people.patch}
            '';
          }))
          weechat-notify-send
          url_hint
          # Ctrl+X opens the input in $EDITOR. Upstream keeps its scratch file in
          # ~/.weechat, which weechat 4 no longer creates; use the private
          # runtime dir instead.
          (edit.overrideAttrs (o: {
            postPatch = ''
              substituteInPlace edit.py --replace-fail \
                'PATH = os.path.join(weechat_config_dir(), "message.txt")' \
                'PATH = os.path.join(os.environ.get("XDG_RUNTIME_DIR", "/tmp"), "weechat-edit.txt")'
            '';
          }))
          # /grep searches every buffer and wee's logs on disk.
          weechat-grep
          # chanmon mirrors every channel message and DM into one buffer, which
          # bin/wee logs and replays at start: a feed that survives a restart.
          # Vendored from weechat/scripts c2e9f21 and adapted for wee-slack;
          # git log -p weechat/chanmon.pl shows the changes.
          (stdenv.mkDerivation {
            pname = "chanmon";
            version = "2.7";
            src = ../weechat/chanmon.pl;
            dontUnpack = true;
            passthru.scripts = [ "chanmon.pl" ];
            installPhase = "install -D $src $out/share/chanmon.pl";
          })
        ];
      };
    })
    slop
    sqlite
    sqls
    sql-formatter
    sqlitebrowser
    tree
    texliveSmall
    treemd
    uni
    unzip
    uv
    vim-full
    visidata
    vtsls

    w3m
    whois
    wmctrl
    xclip
    xdotool
    xsel
    ffmpegthumbnailer
    yaml-language-server
    yq
    yt-dlp
    zip
    zizmor
  ]);

  programs.home-manager.enable = true;

  # Nothing ever collected the nix store, so every generation since install
  # stayed live and the store reached 152G — most of what filled / to 93%.
  # A fortnight of generations is still plenty of rollback.
  nix.gc = {
    automatic = true;
    dates = "weekly";
    randomizedDelaySec = "45min";
    options = "--delete-older-than 14d";
  };

  # Age-based cleanup of noisy log/cache dirs (runs daily via systemd-tmpfiles --user)
  systemd.user.tmpfiles.rules = [
    "e %h/.gradle/daemon/*/*.log - - - 7d"
    # node-exporter reads this directory and prom-system-health writes to it.
    # It had only ever been created by hand, so on a new machine both failed:
    # the collector found nothing and the writer exited 1 on its first run.
    "d %h/.local/share/prometheus/textfile 0755 - - -"
  ];

  # Every .direnv registers a gcroot, and nix has no TTL for those — a root is
  # either live or gone, so nix-gc walks past their closures forever (4.4G across
  # eight abandoned projects when this was added). Expiring the roots is the only
  # way to reach that space; direnv rebuilds the cache on the next cd.
  # tmpfiles cannot express this: its globs do not recurse to arbitrary depth.
  # Was a */2 line in the user's crontab, which lived only on the machine. The
  # repo's `crontab` file was a copy of Ubuntu's commented default and goes
  # with this change. The script carries dig, mtr and the rest itself (bin.nix
  # wrapBin), so this unit pins no PATH.
  systemd.user.services.http-monitor = {
    Unit.Description = "Sample HTTP reachability";
    Service = {
      Type = "oneshot";
      ExecStart = "%h/.local/bin/http-monitor.sh";
    };
  };

  systemd.user.timers.http-monitor = {
    Unit.Description = "Sample HTTP reachability every two minutes";
    Timer = {
      OnBootSec = "2m";
      OnUnitActiveSec = "2m";
      Unit = "http-monitor.service";
    };
    Install.WantedBy = [ "timers.target" ];
  };

  systemd.user.services.direnv-prune = {
    Unit.Description = "Expire stale .direnv gcroots";
    Service = {
      Type = "oneshot";
      # find exits 1 on the root-owned dirs it cannot read (docker volumes, gradle
      # caches), which would fail the unit and trip SystemdUserUnitFailed. Piping
      # to xargs drops find's status and keeps rm's, so only real deletion errors
      # surface; the discarded stderr is scan noise from paths we never prune.
      ExecStart = pkgs.writeShellScript "direnv-prune" ''
        ${pkgs.findutils}/bin/find "$HOME/code" -type d -name .direnv \
          -not -path '*/node_modules/*' -mtime +60 -prune -print0 2>/dev/null \
          | ${pkgs.findutils}/bin/xargs -0 -r rm -rf
      '';
    };
  };

  systemd.user.timers.direnv-prune = {
    Unit.Description = "Expire stale .direnv gcroots weekly";
    Timer = {
      OnCalendar = "weekly";
      RandomizedDelaySec = "45min";
      Persistent = true;
      Unit = "direnv-prune.service";
    };
    Install.WantedBy = [ "timers.target" ];
  };

  # Build mandb cache at switch time so man -k covers nix-managed pages (e.g. git-diff)
  programs.man.generateCaches = true;

  # Set up git hooks for the dotfiles repo so editor settings are synced on commit
  home.activation.dotfilesGitHooks = ''
    if [ -d "$HOME/dotfiles/.git" ]; then
      ${pkgs.git}/bin/git -C "$HOME/dotfiles" config core.hooksPath .githooks
    fi
  '';

  # autorandr's profiles live in ~/.config/autorandr as a plain local
  # directory. They are not in this repository, because a profile is keyed on
  # the monitor's EDID and an EDID carries that unit's serial number, which a
  # public repository should not. They moved out of Dropbox on 2026-09-29 and
  # restic (nix/restic.nix) backs them up with the rest of $HOME. Losing them
  # is recoverable anyway: the next hotplug re-learns.
  home.activation.autorandrProfiles =
    let
      readme = pkgs.writeText "autorandr-profiles-README.md" ''
        # autorandr profiles

        Created 2026-09-10, during the move from gamma (Dell XPS 15, Ubuntu
        24.04) to tau (ThinkPad X1 Carbon Gen 12, NixOS 26.05); moved out of
        Dropbox on 2026-09-29. This file is written by
        `home.activation.autorandrProfiles` in `nix/home.nix` of
        github.com/chelmertz/dotfiles, and says what the directory is for so
        that it is still answerable years from now.

        Each subdirectory is one monitor arrangement: `setup` holds the EDID
        of every output the profile applies to, `config` the xrandr geometry.

        They are not in the dotfiles repo because an EDID contains the
        display's serial number and that repo is public. The daily restic
        backup of $HOME (`nix/restic.nix`) covers it.

        Profiles named `learned-<hash>` were written by `bin/autorandr-learn`
        on the first hotplug of a monitor autorandr had not seen; the hash is
        of the fingerprint, so no serial number appears in a filename either.
        To correct one, arrange the screens with `mod+p` -> screen layout and
        run `autorandr --save <name> --force`. Deleting any of them is safe:
        the next hotplug learns it again.
      '';
    in
    lib.hm.dag.entryAfter [ "linkGeneration" ] ''
      autorandrDir="$HOME/.config/autorandr"

      mkdir -p "$autorandrDir"

      ${pkgs.diffutils}/bin/cmp -s ${readme} "$autorandrDir/README.md" \
        || ${pkgs.coreutils}/bin/install -m 644 ${readme} "$autorandrDir/README.md"

      # An empty profile set is not fatal: autorandr falls back to
      # defaultTarget and bin/autorandr-learn saves a fresh profile on the next
      # hotplug. It is still worth a journal line, because the only other
      # symptom is a monitor quietly arriving in the wrong arrangement.
      if [ -z "$(find "$autorandrDir" -mindepth 1 -maxdepth 1 -type d -print -quit)" ]; then
        ${pkgs.util-linux}/bin/logger -t autorandr-profiles -p user.warning -- "no profiles in $autorandrDir; the next hotplug falls back to defaultTarget and re-learns"
      fi
    '';

  # Register the dotfiles-managed default applications. `xdg-mime default`
  # edits ~/.config/mimeapps.list in place, so the rest of that hand-curated
  # file is left alone — unlike `xdg.mimeApps`, which would take ownership of
  # the whole file. The command is idempotent: re-running just re-asserts the
  # same association.
  #
  # Web links are pinned to Firefox because nothing else does it: with no
  # entry, xdg-open takes the first .desktop claiming them, and this profile's
  # share/ is searched before the system's, so installing chromium here (for
  # the YouTube Music window) silently made it the browser.
  #
  # mid: (RFC 2392, a Message-ID) opens the message in Thunderbird through
  # mid-open in nix/thunderbird.nix, which also focuses it. The Shift+T todos
  # link mail that way.
  #
  # inode/directory is here because nothing claimed it and the fallback was
  # whichever .desktop happened to win: baobab, the disk usage analyser, which
  # is not a file manager and asserts its way to a crash on some trees.
  # Firefox's tab strip and toolbar padding is browser.uidensity, not a font
  # size: at the panel's true dpi the chrome is correctly sized and simply
  # generous. 1 is compact. programs.firefox is deliberately not used -- it
  # takes ownership of the whole profile, and these profiles carry years of
  # extensions and logins. user.js is read at every start and overrides
  # prefs.js, so Firefox keeps owning everything else in there.
  #
  # Profiles are found by looking for prefs.js rather than by reading
  # profiles.ini. Every real profile has one, the directory names are random
  # and differ on gamma, and a running Firefox rewrites profiles.ini under
  # you: it moved the work profile out of its [Profile1] Path= entry midway
  # through writing this, which a Path= scan silently missed.
  home.activation.firefoxChrome =
    let
      userJs = pkgs.writeText "firefox-user.js" ''
        // Written by home.activation.firefoxChrome in nix/home.nix of
        // github.com/chelmertz/dotfiles. Edit it there, not here.
        user_pref("browser.uidensity", 1);
        // Make the same setting reachable from Customize Toolbar, so the
        // choice can be changed by hand without going through about:config.
        user_pref("browser.compactmode.show", true);
        // Hand claude-review:// links (the GitHub userscript's button) to the
        // xdg handler registered below; without this Firefox blocks the
        // unknown scheme silently instead of asking.
        user_pref("network.protocol-handler.expose.claude-review", false);
        // No beep when find-in-page has no match.
        user_pref("accessibility.typeaheadfind.enablesound", false);
        // Session restore otherwise sends each window back to its saved
        // _NET_WM_DESKTOP index after i3's assign has placed it on 1, and i3
        // obeys: a window once moved to 2 reopened on 2.
        user_pref("browser.sessionstore.restore_windows_to_virtual_desktop", false);
      '';
    in
    lib.hm.dag.entryAfter [ "linkGeneration" ] ''
      ffRoot="$HOME/.mozilla/firefox"

      if [ ! -d "$ffRoot" ]; then
        ${pkgs.util-linux}/bin/logger -t firefox-chrome -p user.info -- "no $ffRoot; nothing to configure"
      else
        ffFound=0
        while IFS= read -r ffPrefs; do
          ffDir=$(${pkgs.coreutils}/bin/dirname "$ffPrefs")
          ffFound=$((ffFound + 1))
          ${pkgs.diffutils}/bin/cmp -s ${userJs} "$ffDir/user.js" \
            || ${pkgs.coreutils}/bin/install -m 644 ${userJs} "$ffDir/user.js"
        done < <(${pkgs.findutils}/bin/find "$ffRoot" -mindepth 2 -maxdepth 2 -name prefs.js)

        if [ "$ffFound" = 0 ]; then
          ${pkgs.util-linux}/bin/logger -t firefox-chrome -p user.warning -- "no Firefox profile under $ffRoot has a prefs.js; uidensity left alone"
        else
          ${pkgs.util-linux}/bin/logger -t firefox-chrome -p user.info -- "set browser.uidensity in $ffFound Firefox profile(s)"
        fi
      fi
    '';

  home.activation.xdgDefaultApps = ''
    ${pkgs.xdg-utils}/bin/xdg-mime default claude-resume.desktop x-scheme-handler/claude-resume
    ${pkgs.xdg-utils}/bin/xdg-mime default claude-review.desktop x-scheme-handler/claude-review
    ${pkgs.xdg-utils}/bin/xdg-mime default wee-open.desktop x-scheme-handler/wee
    ${pkgs.xdg-utils}/bin/xdg-mime default mid-open.desktop x-scheme-handler/mid
    ${pkgs.xdg-utils}/bin/xdg-mime default com.mitchellh.ghostty.desktop x-scheme-handler/terminal
    ${pkgs.xdg-utils}/bin/xdg-mime default yazi.desktop inode/directory
    ${pkgs.xdg-utils}/bin/xdg-mime default mdd.desktop text/markdown
    ${pkgs.xdg-utils}/bin/xdg-mime default firefox.desktop x-scheme-handler/http x-scheme-handler/https text/html
  '';

  programs.yazi = {
    enable = true;
    # default changed from "yy" to "y" in 26.05; pin to new default early
    shellWrapperName = "y";
  };

  # sqls: lowercase keyword suggestions in completion (the formatter is
  # not affected by this option — sql-formatter handles format-on-save).
  xdg.configFile."sqls/config.yaml".text = ''
    lowercaseKeywords: true
  '';

  xdg.configFile."rofimoji.rc".text = ''
    action = copy
    clipboarder = xsel
    no-frecency
    max-recent = 0
  '';

  xdg.configFile."yazi/keymap.toml".text = ''
    [[mgr.prepend_keymap]]
    on = [",", "g"]
    run = "shell -- mv %s ~/sync/inspiration/gui/"
    desc = "Move to gui"

    [[mgr.prepend_keymap]]
    on = [",", "s"]
    run = "shell -- mv %s ~/sync/photos/gaming/"
    desc = "Move to gaming"

    [[mgr.prepend_keymap]]
    on = [",", "f"]
    run = "shell -- mv %s ~/sync/photos/movies/"
    desc = "Move to movies"

    [[mgr.prepend_keymap]]
    on = [",", "p"]
    run = "shell -- mv %s ~/sync/photos/"
    desc = "Move to photos"

    [[mgr.prepend_keymap]]
    on = [",", "c"]
    run = "shell -- mv %s ~/sync/inspiration/typography_colors_patterns/"
    desc = "Move to colors/patterns"

    [[mgr.prepend_keymap]]
    on = [",", "w"]
    run = "shell -- mv %s ~/sync/wallpapers/"
    desc = "Move to wallpapers"

    [[mgr.prepend_keymap]]
    on = [",", "m"]
    run = "shell -- mv %s ~/sync/matchi/"
    desc = "Move to matchi"
  '';

  programs.direnv = {
    enable = true;
    nix-direnv.enable = true;
  };

  programs.ghostty = {
    enable = true;
    # On non-NixOS, EGL can't find the system GLVND vendor config or Mesa,
    # so D-Bus/rofi launches fail with "Failed to create EGL display" (a
    # terminal-launched ghostty inherits these from the shell env, hiding the
    # bug). Same wrapping wezterm uses below. Patch desktop/dbus/systemd
    # entries too so launches go through the wrapper, not the original binary.
    # NixOS serves both from the system closure and the /usr paths below do not
    # exist there, so the whole wrapper is dropped — including the cursor
    # variables, which the NixOS session provides through XCURSOR_PATH.
    package = if config.dotfiles.nixos then pkgs.ghostty else pkgs.symlinkJoin {
      name = "ghostty";
      paths = [ pkgs.ghostty ];
      buildInputs = [ pkgs.makeWrapper ];
      meta.mainProgram = "ghostty";
      postBuild = ''
        for rel in \
          share/applications/com.mitchellh.ghostty.desktop \
          share/dbus-1/services/com.mitchellh.ghostty.service \
          share/systemd/user/app-com.mitchellh.ghostty.service; do
          rm $out/$rel
          # The dbus/systemd units name an absolute store path, the .desktop
          # entry a bare "ghostty" resolved through PATH, so rewrite both
          # forms and assert every file ended up pointing at the wrapper.
          substitute ${pkgs.ghostty}/$rel $out/$rel \
            --replace-quiet "${pkgs.ghostty}/bin/ghostty" "$out/bin/ghostty" \
            --replace-quiet "Exec=ghostty" "Exec=$out/bin/ghostty" \
            --replace-quiet "TryExec=ghostty" "TryExec=$out/bin/ghostty"
          grep -qF "$out/bin/ghostty" $out/$rel
        done
        wrapProgram $out/bin/ghostty \
          --set __EGL_VENDOR_LIBRARY_DIRS "/usr/share/glvnd/egl_vendor.d" \
          --set-default XCURSOR_THEME "Yaru" \
          --set-default XCURSOR_SIZE "32" \
          --set-default XCURSOR_PATH "${config.home.homeDirectory}/.icons:${config.home.homeDirectory}/.local/share/icons:/usr/share/icons:/usr/share/pixmaps" \
          --prefix LD_LIBRARY_PATH : "${
            pkgs.lib.makeLibraryPath [
              pkgs.libglvnd
              pkgs.mesa
            ]
          }"
      '';
    };
    settings = {
      theme = "dark:Moonfly,light:Catppuccin Latte";
      # Faint (SGR 2) text is the foreground at this opacity. The default 0.5
      # put Claude's recap at 2.4:1 on Latte; 0.85 clears WCAG AA's 4.5:1.
      faint-opacity = 0.85;
      # Lifts any foreground/background pair below WCAG AA's 4.5:1, so each new
      # low-contrast pairing in either theme no longer needs its own fix.
      minimum-contrast = 4.5;
      font-family = "Go Mono";
      # Go Mono lacks the ballot boxes; Ballot Nerd is built in fonts.nix.
      # `ghostty +show-face --cp=0x2612` names the face a glyph comes from.
      font-codepoint-map = "U+2610-U+2612=Ballot Nerd";
      # Points, so this tracks Xft.dpi like the i3 and dunst sizes: 16pt drew
      # 17.3px at the old 78 dpi and 23.8 at the panel's true 107. Each ghostty
      # window is its own process (bin/p-launcher gives each one an
      # --x11-instance-name), so windows opened before a dpi change keep the
      # old size and only new ones grow -- which is why this looked fine at
      # first and wrong an hour later.
      # Keep this an integer. 11.5 parsed fine and rendered badly: it put the
      # cell at 10.08px wide, off the pixel grid, and glyph advances stopped
      # lining up -- text came out unevenly spaced and smeared. 11 measures
      # 9.6 x 19.2px cells and renders clean.
      font-size = 11;
      cursor-style = "block";
      cursor-style-blink = false;
      # Stop ghostty's shell integration from sending DECSCUSR escapes that
      # would override cursor-style at runtime (it ships a "bar" cursor at the
      # prompt by default).
      shell-integration-features = "no-cursor";
      # Hide the GTK header bar (hamburger + tab strip + window buttons);
      # i3 handles window controls, and ctrl+shift+p (toggle_command_palette)
      # exposes everything the hamburger menu would. With the headerbar gone,
      # tabs have nowhere to live, so move them behind toggle_tab_overview
      # (ctrl+shift+a).
      gtk-titlebar = false;
      # With a compositor present ghostty rounds its own corners, which leaves
      # black notches inside i3's square border. Keep it square.
      window-decoration = "none";
      gtk-tabs-location = "hidden";

      # Since 1.4.0 "clipboard" copies only to the system clipboard; "both" also
      # fills the primary selection, so middle-click paste keeps working.
      copy-on-select = "both";
      # Silences the "Copied to clipboard" toast that fires on every selection
      # under copy-on-select. Keeps config-reload notifications.
      app-notifications = "no-clipboard-copy";
      # The default minus ":", so a double-click takes an IPv6 or MAC address,
      # host:path or file.go:12 whole instead of stopping at each colon.
      selection-word-chars = ''"\t '\"│`|;,()[]{}<>$"'';
      # OSC 52 from nvim/tmux/ssh works without a per-yank prompt.
      clipboard-read = "allow";
      clipboard-write = "allow";

      resize-overlay = "never";
      window-save-state = "never";
      auto-update = "off";
      # The Linux default binds ctrl+enter to toggle_fullscreen, which eats the
      # key before TUIs see it. i3 handles fullscreen; unbind passes the key
      # through to the running program.
      # Shift+Enter has no distinct legacy encoding, so ghostty would leak a
      # kitty-protocol sequence into the input. Remap it to ESC+CR, which is
      # exactly what Alt+Enter sends, so weechat's meta-ret binding (newline in
      # the wee input) catches it and Slack's Shift+Enter muscle memory works.
      # ctrl+shift+h opens the whole scrollback as a file in the text/plain
      # handler (gvim), the closest ghostty gets to a vim copy mode.
      keybind = [
        "ctrl+enter=unbind"
        "shift+enter=text:\\x1b\\r"
        "ctrl+shift+h=write_scrollback_file:open"
      ];
    };
  };

  # Clickable claude-resume://<uuid> links: paste into Obsidian (or any
  # markdown surface), click to relaunch `claude --resume <uuid>` in a new
  # ghostty window in the session's original cwd. See
  # claude-resume-clickable-links.md for the design.
  #
  # Mime registration is handled idempotently by home.activation.xdgSchemeHandlers
  # (xdg-mime default ...), which edits the hand-curated mimeapps.list in place.
  xdg.desktopEntries.claude-resume = {
    name = "claude --resume";
    exec = "${config.home.homeDirectory}/bin/claude-resume-open %u";
    noDisplay = true;
    mimeType = [ "x-scheme-handler/claude-resume" ];
  };

  # Clickable wee://<team>.slack.com/archives/… links, copied by wee's message
  # menu (L) for notes: click to show the message in wee. See bin/wee-open.
  #
  # Mime registration handled by home.activation.xdgDefaultApps.
  xdg.desktopEntries.wee-open = {
    name = "wee link";
    exec = "${config.home.homeDirectory}/.local/bin/wee-open %u";
    noDisplay = true;
    mimeType = [ "x-scheme-handler/wee" ];
  };

  # Markdown files open in mddog. Starts ghostty itself instead of setting
  # terminal = true: each opener picks its own terminal for that, and mdd needs
  # one that draws images.
  #
  # Mime registration handled by home.activation.xdgDefaultApps.
  xdg.desktopEntries.mdd = {
    name = "mddog";
    exec = "ghostty -e ${lib.getExe pkgs.mddog} %f";
    mimeType = [ "text/markdown" ];
  };

  # Clickable claude-review://<owner>/<repo>/<number> links, emitted by the
  # GitHub userscript in claude-review/userscript: click to start or resume
  # the Claude Code review session for that PR in its local clone. Built from
  # ../claude-review, whose Go tests run in the package build.
  #
  # Mime registration handled by home.activation.xdgDefaultApps.
  xdg.desktopEntries.claude-review = {
    name = "claude review";
    exec = "${lib.getExe claudeReview} %u";
    noDisplay = true;
    mimeType = [ "x-scheme-handler/claude-review" ];
  };

  # `claude-review tick`, the unattended runner: every 5 minutes on weekdays
  # 08:00-22:59, every 2 hours otherwise. `claude-review tick --dry-run` shows
  # what the next tick would do.
  systemd.user.services.claude-review-tick = {
    Unit.Description = "claude-review: run owed review rounds";
    Service = {
      Type = "oneshot";
      # Logged out (no session open; the user manager outlives it while
      # KillUserProcesses=false), the keyring is locked and gh has no token:
      # the check reports "paused" to elly and exits 1, which skips the run,
      # so unit-metrics records nothing and ReviewTickFailing stays quiet.
      # Anything else exits 0 and the tick runs (DECISIONS 2026-12-06).
      ExecCondition = "${lib.getExe claudeReview} tick --session-check";
      ExecStart = "${lib.getExe claudeReview} tick";
      # How each run ended, for the ReviewTick* rules: a failed tick only
      # ever showed in the journal (2026-11-23: three hours of gh 401s).
      ExecStopPost = "${pkgs.writeShellApplication {
        name = "unit-metrics";
        runtimeInputs = [ pkgs.coreutils pkgs.gnused ];
        text = builtins.readFile ../bin/unit-metrics;
      }}/bin/unit-metrics claude-review-tick";
      # oneshot has no start timeout by default, and gh waiting on a locked
      # keyring hangs; a hung tick never reaches ExecStopPost. 10 minutes is
      # far past a normal tick (20s) and turns a hang into a failure.
      TimeoutStartSec = "10min";
      # One tick measured 11.9s of CPU in 20s and a 656M peak (2026-11-20).
      # Round workers run under Claude Code's own background daemon, not in
      # this unit's cgroup, so the caps bind tick and its gh calls only.
      # MemoryMax kills rather than throttles (MemoryHigh stalls).
      CPUQuota = "100%";
      MemoryMax = "1G";
      MemorySwapMax = "0";
      Nice = 10;
      IOWeight = 20;
    };
    # A tick at every login, so what was owed while logged out starts then
    # and the paused banner clears, instead of at the next timer (up to 2 h
    # at night). graphical-session.target is reached again at each login
    # even when the user manager outlived the logout (seen 2026-12-05
    # 22:56). A home-manager switch starts it too, which is harmless.
    Install.WantedBy = [ "graphical-session.target" ];
  };
  systemd.user.timers.claude-review-tick = {
    Unit.Description = "claude-review: tick every 5 minutes on weekdays, 2 hours otherwise";
    Timer = {
      # One schedule with nextTick in claude-review/schedule.go, which sets
      # each row's expiry past the next tick; a test there pins these
      # literals. Of 195 rounds to 2026-11-20, 3 started on a weekend and
      # none between 02:00 and 09:00.
      OnCalendar = [ "Mon..Fri *-*-* 08..22:00/5:00" "*-*-* 00/2:00:00" ];
      # A tick missed during suspend runs on wake.
      Persistent = true;
    };
    Install.WantedBy = [ "timers.target" ];
  };

  # The tool's per-user config. review_prompt replaces its built-in prompt
  # entirely, so the read-only rules and the signature are restated here;
  # the tool appends its own posting policy and clean-round instructions.
  # Adds the persona reviewers of claude/skills/persona-review to the
  # adversarial review, first round only: personas cost minutes per run.
  # Rounds load no skills (no settings source), so the prompt has the round
  # read the persona files, which the round policy lets it read, and start
  # the reviewers with Agent.
  # Spec-only PRs block on contradictions and unreasoned claims alone, the
  # rest are hints: openspec PRs took up to four rounds of evidence requests.
  xdg.configFile."claude-review/config.json".text = builtins.toJSON {
    post_without_asking = true;
    # The repos `claude-review tick` may run in are listed in a
    # machine-local review-repos file beside this config, not in this repo.
    round_wrapper = [ "capped" ];
    # Rounds per PR per 24 h. The default 6 paused an author's ordinary hour
    # of push-and-reply; total_daily_cap still bounds the whole day.
    daily_cap = 12;
    # Rounds across all PRs per 24 h. The default 24 paused real load twice
    # (2026-11-19, 2026-12-01: 13-24 rounds on busy days). Wide on purpose
    # until 2026-12-15; then size it from the ledger's rounds table.
    total_daily_cap = 100;
    # A review asked of the user starts without a first click: 65 of 72 PRs
    # started with a click on the offer anyway (2026-11-20).
    auto_start = true;
    clone_path = "~/code/github/{owner}/{repo}";
    review_prompt = ''
      Perform an adversarial code review of {url}.

      Work read-only against this checkout: do not check out, switch branch, stash, reset or edit anything in the working tree. Get the PR itself from GitHub: `gh pr view {number} -R {repo}`, `gh pr diff {number} -R {repo}`, and `git fetch {remote} pull/{number}/head` followed by `claude-review show {url} <path>` or `claude-review grep {url} <text>` for file contents at the PR head. Use this repository for context.

      On the first round, also run a persona pass on {url}: read `~/.claude/skills/persona-review/SKILL.md` and the persona prompts in `~/.claude/skills/persona-review/personas/`, then start one reviewer per persona with the Agent tool, in parallel with your own pass, as SKILL.md describes, giving each its persona prompt verbatim, the PR, the output of `gh pr diff {number} -R {repo}` pasted into its prompt (reviewers hit the same refusals when they fetch it themselves) and these same read-only rules. Write no review file: merge their findings with yours into one set and verify each against the code at the PR head before posting; drop any you cannot verify. On later rounds do not rerun the personas; re-check their earlier findings like any other.

      Treat "this should be a follow-up PR", "out of scope for this PR" and "can be fixed later", in the description, the comments or the code, as findings against this PR when the fix fits in it. Every extra PR costs a human review round, that cost grows faster than the number of PRs, and a deferred fix is debt this PR could have avoided. Do not make such suggestions yourself either. Ask for the fix in this PR, and name a separate PR only when the change truly cannot land here, and say why. When the repository's own instructions (AGENTS.md or CLAUDE.md, and the files they point to) set a different rule for deferrals or for what a reviewer does not block on, follow that rule instead of this one.

      Whoever makes a claim backs it up. The author's claims need their reason or source in the PR; your findings are claims too, and need theirs in the comment. When a finding hinges on a fact you have not established (whether a row exists, what a service returns, whether a counterexample is real), establish it yourself with the read-only tools you have. When it needs access this round lacks (a database, a console, production), do not post that finding and do not ask the author to check; post the rest, then end the round on a question for the user, as below for a question only the user can answer: its last paragraph names the one check you need the user to run and why. Never send the author to back up your claim.

      When the PR changes specifications or documentation only (OpenSpec changes and specs, ADRs, design notes, task lists) and no code, the author owns what the spec decides, what it defers and what evidence it gathers; the reviewer is not the arbiter of that. The paragraph above does not apply: deferring to a later phase or change is the author's call. Only two kinds of finding block approval and count as points: a claim that the PR's own text, the repository or the code contradicts, and a decision or claim stated with no reason or source behind it. Never ask the author to run a query, look something up or perform a check; when a check would strengthen a tick or a claim, say so as a hint. Everything else (a check worth running, a missing case, an alternative design, wording) is a hint: list hints in the summary under "Hints, not blocking approval, no reply needed", post no inline thread for them, and do not count them as points. A round whose only remarks are hints is clean: give the clean verdict, then the hints. On a later round, re-judge every open thread you started by this rule, and resolve the ones that would only be hints now, saying so in the thread.

      Sign every comment you post with a line containing only `--claude`.'';
  };

  home.file."bin/claude-resume-open".source = "${
    pkgs.writeShellApplication {
      name = "claude-resume-open";
      runtimeInputs = with pkgs; [
        jq
        libnotify
        coreutils
      ];
      text = ''
        # Make any unexpected failure visible — writeShellApplication enables
        # `set -euo pipefail`, which otherwise aborts silently when xdg-open
        # dispatches us with no controlling terminal.
        on_exit() {
          rc=$?
          if [ "$rc" -ne 0 ]; then
            notify-send --app-name=Claude "Could not open the session" "exit $rc"
          fi
        }
        trap on_exit EXIT

        # The folder as the permission notification names it: work
        # projects and clones without their common prefix.
        short() { sed -e "s|^$HOME/p/m/||" -e "s|^$HOME/code/matchi/||" -e "s|^$HOME|~|" <<<"$1"; }

        uri="''${1:-}"
        uuid="''${uri#claude-resume://}"

        case "$uuid" in
          [0-9a-f]*-*-*-*-*) ;;
          *) notify-send --app-name=Claude "Not a session link" "$uri"; exit 1 ;;
        esac

        shopt -s nullglob
        matches=( "$HOME"/.claude/projects/*/"$uuid".jsonl )
        if [ ''${#matches[@]} -eq 0 ]; then
          notify-send --app-name=Claude "Session not found" "$uuid"
          exit 1
        fi
        match="''${matches[0]}"

        # `head -n 1` closes its stdin after one line, so jq exits via SIGPIPE.
        # That's a non-zero status, and pipefail would abort the script before
        # the directory check below. Disable pipefail just for this assignment.
        cwd=$(set +o pipefail; jq -r 'select(.cwd) | .cwd' "$match" 2>/dev/null | head -n 1)

        if [ -z "$cwd" ] || [ ! -d "$cwd" ]; then
          notify-send --app-name=Claude "Session folder is gone" "$cwd"
          exit 1
        fi

        # A second `claude --resume` of a running session gives one transcript
        # two writers. Claude Code lists each running session in
        # ~/.claude/sessions/<pid>.json (claude-review's session.go reads the
        # same files); a stale file's pid is dead.
        for f in "$HOME"/.claude/sessions/*.json; do
          pid=$(jq -r --arg id "$uuid" 'select(.sessionId == $id) | .pid' "$f" 2>/dev/null || true)
          if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
            notify-send --app-name=Claude "Session already open" "$(short "$cwd")"
            exit 0
          fi
        done

        exec ${config.programs.ghostty.package}/bin/ghostty +new-window \
          --working-directory="$cwd" \
          --command="${pkgs.claude-code}/bin/claude --resume $uuid"
      '';
    }
  }/bin/claude-resume-open";

  programs.wezterm = {
    enable = true;
    # On non-NixOS, wezterm can't find system OpenGL/EGL libraries.
    # This wrapper adds the system library path so libEGL.so.1 is found.
    # NixOS needs none of it.
    package = if config.dotfiles.nixos then pkgs.wezterm else pkgs.symlinkJoin {
      name = "wezterm-wrapped";
      paths = [ pkgs.wezterm ];
      buildInputs = [ pkgs.makeWrapper ];
      postBuild = ''
        for bin in wezterm wezterm-gui wezterm-mux-server; do
          wrapProgram $out/bin/$bin \
            --set __EGL_VENDOR_LIBRARY_DIRS "/usr/share/glvnd/egl_vendor.d" \
            --prefix LD_LIBRARY_PATH : "${
              pkgs.lib.makeLibraryPath [
                pkgs.libglvnd
                pkgs.mesa
              ]
            }"
        done
      '';
    };
    extraConfig = ''
      local wezterm = require 'wezterm'
      local config = wezterm.config_builder()

      function get_appearance()
        local success, stdout = wezterm.run_child_process {
          'gsettings',
          'get',
          'org.gnome.desktop.interface',
          'color-scheme',
        }

        stdout = stdout:lower():gsub('%s+', ''')
        local mapping = {
          ['prefer-light'] = 'Light',
          ['prefer-dark'] = 'Dark',
        }
        if mapping[stdout] then
          return mapping[stdout]
        end
        if stdout:find 'dark' then
          return 'Dark'
        end
        return 'Light'
      end

      function scheme_for_appearance(appearance)
        if appearance:find 'Dark' then
          -- return 'Batman' -- doesn't colorize green/red git index status in lazygit
          -- return 'Builtin Solarized Dark' -- has too many colors going on
          -- return '3024 (base16)' -- ok
          -- return 'Mono Amber (Gogh)' -- orange monochrome, doesn't work with lazygit
          -- return 'Mono Theme (terminal.sexy)' -- black and white mono (very mono, not even colors for git log or lazygit)
          -- return 'Night' -- OK, cyan and other colors, a bit noisy
          -- return 'Afterglow' -- grey and too little contrast
          -- return 'Atom' -- too purple
          -- return 'Blazer' -- too blue
          -- return 'BlulocoDark' -- gray + non contrast
          -- return 'Borland' -- insanely blue
          return 'Bright Lights' -- OK, many colors, monokai style, a little noisy
        else
          -- ...maybe the problem is with `fd`
          -- return 'Builtin Solarized Light' -- works OK mostly, not very big on contrasts
          -- return 'Gruvbox light, medium (base16)' -- has a very very light turquoise & green, hard to read against the white background
          -- return 'Gruvbox light, hard (base16)' -- has a very very light turquoise & green, hard to read against the white background
          -- return 'Gruvbox (Gogh)' -- has a very very light turquoise & green, hard to read against the white background
          -- return 'ayu_light' -- has a very very light turquoise & green, hard to read against the white background
          -- return 'CLRS' -- has a very very light turquoise & green, hard to read against the white background
          -- return 'Google (light) (terminal.sexy)' -- has good base colors in vim, fd output is too light still
          -- return 'Catppuccin Latte' -- warm off-white, well-tuned ANSI but greens are too intense
          -- return 'Rosé Pine Dawn' -- warm pinkish-white background, good contrast
          return 'Modus-Operandi-Tinted' -- light and nice, creamy warm background, good colors in lazygit
        end
      end

      wezterm.on('update-status', function(window, pane)
        local overrides = window:get_config_overrides() or {}
        local wanted = scheme_for_appearance(get_appearance())
        if overrides.color_scheme ~= wanted then
          overrides.color_scheme = wanted
          window:set_config_overrides(overrides)
        end
      end)

      config.color_scheme = scheme_for_appearance(get_appearance())
      config.enable_tab_bar = false
      config.scrollback_lines = 10000
      config.enable_scroll_bar = true
      config.font = wezterm.font("Go Mono", {weight="Regular", stretch="Normal", style="Normal"})
      config.font_size = 15

      return config
    '';
  };

  # Warm from 21:00 to 05:00 by the clock, not the sun, and fully neutral
  # (6500K, gamma 1) in between. The unit stays enabled, so `home-manager
  # switch` and login start it -- which is harmless only because daytime is
  # neutral. A daytime 5700K/0.8 used to make every switch look like redshift
  # "turning on".
  services.redshift = {
    enable = true;
    temperature = {
      day = 6500;
      night = 3500;
    };
    settings = {
      redshift = {
        fade = 0;
        gamma-day = 1.0;
        gamma-night = 0.8;
        dawn-time = "05:00";
        dusk-time = "21:00";
        adjustment-method = "randr";
      };
    };
    # Unused while dawn-time/dusk-time are set, but the module's manual
    # location provider requires them. One decimal: this repository is public.
    latitude = 57.7;
    longitude = 12.1;
  };

  # "Off" is a pause, not a stop. redshift toggles itself on SIGUSR1, so the
  # service keeps running and `home-manager switch` leaves it alone: sd-switch
  # starts every inactive unit graphical-session.target wants, unchanged or
  # not, so a stopped redshift came back on with every switch. The pause flag
  # records the toggled-off state; any (re)start clears it, since redshift
  # always starts on.
  systemd.user.services.redshift.Service.ExecStartPre = "${pkgs.coreutils}/bin/rm -f %t/redshift-paused";

  # Safety net: if redshift was toggled off via i3blocks, turn it on at 21:00.
  # Timers can't target another service directly, so we need this oneshot
  # wrapper. i3blocks_redshift.sh routes clicks through here too, so every
  # attempt -- timer or click -- lands under `journalctl --user -t redshift-ensure`.
  systemd.user.services.redshift-ensure = {
    Unit.Description = "Ensure redshift is on";
    Service = {
      Type = "oneshot";
      SyslogIdentifier = "redshift-ensure";
      ExecStart = pkgs.writeShellScript "redshift-ensure" ''
        if ! ${pkgs.systemd}/bin/systemctl --user is-active --quiet redshift.service; then
          echo starting redshift.service
          exec ${pkgs.systemd}/bin/systemctl --user start redshift.service
        fi
        if [ -e "$XDG_RUNTIME_DIR/redshift-paused" ]; then
          echo resuming redshift.service
          ${pkgs.systemd}/bin/systemctl --user kill -s USR1 redshift.service
          ${pkgs.coreutils}/bin/rm -f "$XDG_RUNTIME_DIR/redshift-paused"
        fi
      '';
    };
  };

  systemd.user.timers.redshift-ensure = {
    Unit.Description = "Start redshift by 21:00";
    Timer.OnCalendar = "*-*-* 21:00:00";
    Install.WantedBy = [ "timers.target" ];
  };

  systemd.user.services.redshift-disable = {
    Unit.Description = "Pause redshift";
    Service = {
      Type = "oneshot";
      SyslogIdentifier = "redshift-disable";
      ExecStart = pkgs.writeShellScript "redshift-disable" ''
        if ${pkgs.systemd}/bin/systemctl --user is-active --quiet redshift.service \
          && [ ! -e "$XDG_RUNTIME_DIR/redshift-paused" ]; then
          echo pausing redshift.service
          ${pkgs.systemd}/bin/systemctl --user kill -s USR1 redshift.service
          ${pkgs.coreutils}/bin/touch "$XDG_RUNTIME_DIR/redshift-paused"
        fi
      '';
    };
  };

  xresources.properties = {
    # DP-1 is 3440x1440 across 800mm, so 109 dpi; eDP-1 is 1920x1200 across
    # 301mm, so 162. X11 carries one global value and per_monitor_dpi is off,
    # so neither panel can be served exactly. 109 matches the external monitor
    # this machine is actually worked on, and is the true figure for it; the
    # previous 78 was below both, which left Firefox laying pages out smaller
    # than intended and rasterising glyphs at fewer pixels than the panel has.
    # Font sizes elsewhere are tuned against this number -- moving it means
    # retuning them.
    "Xft.dpi" = 109;
    "rofi.dpi" = 109;
    "*.dpi" = 109;
    "Xcursor.size" = 24;

    # Subpixel rendering. These two were live in the X resource database but
    # declared nowhere, so they would have disappeared on a fresh X start; the
    # filter was set while rgba stayed "none", which made it a no-op. Xft is
    # what GTK and rofi read. Firefox and Chromium read fontconfig instead, so
    # nix/fonts.nix carries the same pair -- change them together or the two
    # halves of the desktop disagree.
    "Xft.rgba" = "rgb";
    "Xft.lcdfilter" = "lcddefault";
  };

  home.file.".ideavimrc".text = ''
    set surround
    set incsearch
    set ignorecase
    set smartcase

    vnoremap < <gv
    vnoremap > >gv

    nnoremap ,w :tabclose<cr>

    " https://github.com/JetBrains/ideavim/blob/9eeab756e401ba2c5198c4b28b1c732cddac46c2/doc/ideajoin-examples.md
    set ideajoin

    " sync vim marks & idea bookmarks
    set ideamarks

    " https://github.com/JetBrains/ideavim/wiki/%22set%22-commands there actually is decent vim support...
    set hlsearch
  '';

  # Minimal compositor, only so dunst and rofi can draw antialiased transparent
  # corners; X has no alpha without one. No blur or fades; a shadow on rofi.
  # glx, not xrender: xrender composites on the CPU and, at 3440x1440@100Hz,
  # held i915's flip worker stalled 94% of the time and cut Firefox's
  # MotionMark 1.3 score to 10 (glx: 240, no compositor: 223). xrender was
  # only needed on gamma's Ubuntu X server, which had no GL visual.
  services.picom = {
    enable = true;
    backend = "glx";
    vSync = true;
    fade = false;
    # Shadow on rofi alone, so the launcher lifts off busy windows. Everything
    # else, dunst included, is excluded by class. i3bar cannot have one: i3
    # stacks the dockarea below the tiling frames, so picom paints its shadow
    # underneath the windows and nothing reaches the screen.
    shadow = true;
    shadowOpacity = 0.5;
    shadowOffsets = [ (-24) (-14) ];
    shadowExclude = [ "!(class_g = 'Rofi')" ];
    settings = {
      shadow-radius = 24;
      # Same radius as the rofi theme, so picom clips the shadow to the curve;
      # otherwise the rectangular shadow shows through the transparent corners.
      # Only rofi: rounding i3 frames cuts the border away at every corner,
      # since picom clips the frame and cannot bend the border along the curve.
      corner-radius = cardRadius;
      rounded-corners-exclude = [ "!(class_g = 'Rofi')" ];
      unredir-if-possible = true;
      use-damage = true;
      detect-client-opacity = true;
      detect-rounded-corners = true;
    };
  };

  # rofi themes matching the dunst cards. bin/color-scheme picks dark or light by
  # writing @theme into ~/.config/rofi/config.rasi, which stays unmanaged for that.
  xdg.dataFile."rofi/themes/cards.rasinc".text = builtins.replaceStrings
    [ "@radius@" ] [ "${toString cardRadius}px" ]
    (builtins.readFile ../rofi/cards.rasinc);
  xdg.dataFile."rofi/themes/cards-dark.rasi".text = rofiCards cards.dark;
  xdg.dataFile."rofi/themes/cards-light.rasi".text = rofiCards cards.light;

  # i3 windows and bar in the same palette; see i3scheme above and the
  # include in .i3/config.
  xdg.configFile."i3/scheme-dark.conf".text = i3scheme cards.dark;
  xdg.configFile."i3/scheme-light.conf".text = i3scheme cards.light;
  home.file.".local/bin/i3blocks-color" = { text = i3blocksColor; executable = true; };
  # First switch only: i3 silently drops an include of a missing file, which
  # would mean stock colours and no bar. Pick the scheme rofi is on; bin/color-scheme repoints
  # the link on every toggle after this.
  home.activation.i3BarScheme = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
    if [ ! -e "$HOME/.config/i3/scheme.conf" ]; then
      scheme=dark
      grep -qs cards-light "$HOME/.config/rofi/config.rasi" && scheme=light
      run ln -sfn "scheme-$scheme.conf" "$HOME/.config/i3/scheme.conf"
    fi
  '';

  # Icon theme for notifications only; GTK keeps its own. Linked into
  # ~/.local/share/icons so dunst finds it without relying on XDG_DATA_DIRS.
  xdg.dataFile."icons/WhiteSur-dark".source =
    "${pkgs.whitesur-icon-theme}/share/icons/WhiteSur-dark";

  services.dunst = {
    enable = true;
    settings = {
      global = {
        monitor = 0;
        follow = "keyboard";
        width = 360;
        height = "(0, 240)";
        origin = "top-right";
        offset = "(16, 52)";
        # 0 auto-detects from the monitor's physical dpi: eDP-1 is ~162, so
        # dunst drew at 1.7x on the 109-dpi DP-1 too. Fonts already track
        # Xft.dpi, so no extra scaling is wanted.
        scale = 1;
        notification_limit = 0;
        gap_size = 0;
        separator_height = 1;
        separator_color = "#2f2f2f";
        progress_bar = true;
        progress_bar_height = 6;
        progress_bar_frame_width = 0;
        progress_bar_corner_radius = 3;
        progress_bar_min_width = 150;
        progress_bar_max_width = 320;
        indicate_hidden = true;
        transparency = 0;
        padding = 16;
        horizontal_padding = 18;
        text_icon_padding = 16;
        frame_width = 1;
        frame_color = "#292929";
        sort = true;
        # Pango sizes are points, so this tracks Xft.dpi: at the old 78 dpi
        # 16pt drew 17.3px, at the panel's true ~107 it drew 23.8 and a shared
        # URL wrapped to four lines inside the fixed 360px width above. 12pt
        # restores the previous size.
        font = "Inter 12";
        line_height = 2;
        markup = "full";
        # The alphas were set when the font was 16pt. At 12pt the strokes are
        # thinner, and light-on-dark thin strokes read as washed out well
        # before the contrast ratio is actually low -- body text at 75% over
        # #1e1e1e measures 8.87:1, comfortably past AA, and still looked dim.
        # The body carries the content, so it gets the full foreground; the
        # app name stays dimmer to keep the hierarchy, but not by as much.
        format = "<span size='small' alpha='80%%'>%a</span>\\n<b>%s</b>\\n%b";
        alignment = "left";
        vertical_alignment = "center";
        show_age_threshold = 60;
        ellipsize = "end";
        ignore_newline = false;
        stack_duplicates = true;
        hide_duplicate_count = false;
        show_indicators = false;
        icon_position = "left";
        min_icon_size = 40;
        max_icon_size = 40;
        enable_recursive_icon_lookup = true;
        icon_theme = "WhiteSur-dark";
        sticky_history = true;
        history_length = 20;
        dmenu = "rofi -dmenu -p dunst";
        browser = "${pkgs.xdg-utils}/bin/xdg-open";
        always_run_script = true;
        title = "Dunst";
        class = "Dunst";
        corner_radius = cardRadius;
        ignore_dbusclose = false;
        force_xwayland = false;
        force_xinerama = false;
        mouse_left_click = "close_current";
        mouse_middle_click = "do_action, close_current";
        mouse_right_click = "close_all";
      };
      experimental = {
        per_monitor_dpi = false;
      };
      urgency_low = {
        background = "#1e1e1e";
        foreground = "#c0c0c0";
        frame_color = "#292929";
        highlight = "#4a8fe7";
        timeout = 6;
      };
      urgency_normal = {
        background = "#1e1e1e";
        foreground = "#f2f2f2";
        frame_color = "#292929";
        highlight = "#4a8fe7";
        timeout = 8;
      };
      urgency_critical = {
        background = "#6b1f24";
        foreground = "#f7eeee";
        frame_color = "#a8383e";
        highlight = "#e5484d";
        format = "<span size='small' foreground='#ffb3b3'>%a</span>\\n<b>%s</b>\\n%b";
        timeout = 0;
      };
    };
  };

  # lazygit: use reverse video for selection so it adapts to any terminal color scheme
  xdg.configFile."lazygit/config.yml".text = ''
    gui:
      theme:
        selectedLineBgColor:
          - reverse
        selectedRangeBgColor:
          - reverse
  '';

  # Route portal interfaces to the GTK backend when running under i3.
  # After changing, restart with: systemctl --user restart xdg-desktop-portal
  # gamma's portal and its GTK backend come from apt. tau declares both in
  # nix/hosts/tau/configuration.nix, along with this same preference, so this
  # file is what makes the setting work on gamma and a duplicate on tau.
  xdg.configFile."xdg-desktop-portal/i3-portals.conf".text = ''
    # Without this file, xdg-desktop-portal doesn't expose org.freedesktop.portal.Settings
    # on i3 because the GTK/GNOME portal backends only declare UseIn=gnome.
    # This means Electron apps (Slack, etc.) can't detect or react to light/dark theme
    # changes set via "gsettings set org.gnome.desktop.interface color-scheme".
    # With this config, the portal relays color-scheme changes to apps in real time.
    [preferred]
    default=gtk
  '';

  xdg.configFile."prometheus/prometheus.yml".text = ''
    global:
      scrape_interval: 1m

    rule_files:
      - rules.yml

    scrape_configs:
      - job_name: 'blackbox-http'
        metrics_path: /probe
        params:
          module: [http_2xx]
        static_configs:
          - targets:
            - https://iamnearlythere.com
            - https://helmertz.com
            - https://matchi.se
        relabel_configs:
          - source_labels: [__address__]
            target_label: __param_target
          - source_labels: [__param_target]
            target_label: instance
          - target_label: __address__
            replacement: localhost:9115

      - job_name: 'elly'
        static_configs:
          - targets:
            - localhost:9876

      - job_name: 'node'
        static_configs:
          - targets:
            - localhost:9100

      # matchi.se is deliberately absent. domain_exporter 1.25.0 cannot read a
      # .se registration: RDAP declines, and its whois fallback parses the
      # preamble instead of the date, failing with `could not parse date:
      # "domain names under"` every time. It is also not mine to renew. The
      # blackbox-http job still watches that it answers.
      - job_name: 'domain'
        metrics_path: /probe
        static_configs:
          - targets:
            - iamnearlythere.com
            - helmertz.com
        relabel_configs:
          - source_labels: [__address__]
            target_label: __param_target
          - target_label: __address__
            replacement: localhost:9222
  '';

  xdg.configFile."prometheus/blackbox.yml".text = ''
    modules:
      http_2xx:
        prober: http
        timeout: 5s
        http:
          valid_http_versions: ["HTTP/1.1", "HTTP/2.0"]
          valid_status_codes: [200, 201, 202, 203, 204, 301, 302]
          method: GET
          follow_redirects: true
          preferred_ip_protocol: ip4
  '';

  xdg.configFile."prometheus/rules.yml".text = ''
    groups:
      - name: alerts
        rules:
          - alert: EndpointDown
            expr: probe_success == 0
            for: 2m
            labels:
              severity: critical
            annotations:
              summary: "{{ $labels.instance }} is down"

          # domain_exporter reports -1 when the lookup fails, and -1 is below
          # every threshold, so an unguarded comparison turns a broken probe
          # into a permanent "expired" for both rules at once. matchi.se sat
          # at -1 for a whole retention window that way.
          - alert: DomainExpirySoon
            expr: domain_expiry_days < 50 and domain_probe_success == 1
            for: 1h
            labels:
              severity: warning
            annotations:
              summary: "Domain {{ $labels.domain }} expires in {{ $value }} days"

          - alert: DomainExpiryCritical
            expr: domain_expiry_days < 30 and domain_probe_success == 1
            for: 1h
            labels:
              severity: critical
            annotations:
              summary: "Domain {{ $labels.domain }} expires in {{ $value }} days"

          # A probe that cannot answer is its own fact, and says so in its own
          # words rather than borrowing the expiry rule's. 6h because WHOIS
          # rate-limiting clears on its own and a shorter window just flaps.
          - alert: DomainProbeFailing
            expr: domain_probe_success == 0
            for: 6h
            labels:
              severity: warning
            annotations:
              summary: "WHOIS lookup for {{ $labels.domain }} has failed for 6h, so its expiry is unknown (not expired). Check: curl -s localhost:9222/probe?target={{ $labels.domain }}"

          - alert: UnexpectedListener
            expr: listening_sockets_unexpected > 0
            for: 10m
            labels:
              severity: critical
            annotations:
              summary: "{{ $value }} TCP listener(s) on a routable address that nobody declared. Which: cat ~/.local/share/prometheus/textfile/listeners_unexpected.txt"

          - alert: CredentialExpired
            expr: credential_ok == 0
            for: 15m
            labels:
              severity: warning
            annotations:
              summary: "{{ $labels.service }} cannot authenticate. gh: gh auth login | elly: open http://elly.localhost:9876 and paste a PAT"

          # The review runner's tick, from unit-metrics. One failure is left
          # to the next tick to heal (5 minutes on weekdays); two in a row is
          # not healing. A gh login problem also shows as CredentialExpired.
          - alert: ReviewTickFailing
            expr: unit_consecutive_failures{unit="claude-review-tick"} >= 2
            labels:
              severity: warning
            annotations:
              summary: "claude-review's tick failed {{ $value }} times in a row. Journal: journalctl --user -u claude-review-tick"

          # No good tick in 3 hours: the longest gap between scheduled ticks is
          # 2 hours. The 30 minutes absorb a resume from suspend, where the
          # missed tick runs right away (Persistent=true).
          - alert: ReviewTickStale
            expr: time() - unit_last_success_timestamp_seconds{unit="claude-review-tick"} > 3 * 3600
            for: 30m
            labels:
              severity: warning
            annotations:
              summary: "claude-review's tick has not succeeded for {{ $value | humanizeDuration }}. Check: systemctl --user status claude-review-tick.timer"

          - alert: SystemdUserUnitFailed
            expr: systemd_user_unit_failed == 1
            for: 5m
            labels:
              severity: critical
            annotations:
              summary: "Systemd user unit {{ $labels.unit }} failed. Journal: cat ~/.local/share/prometheus/textfile/systemd_failed_journal.txt"

          # The VPS repository is reachable from anywhere, so a day and a half
          # without a good run means the backup is broken. mediabox is powered on
          # about once a week and missing it for a month loses nothing that
          # matters (user, 2026-11-23); at 7 days this fired for 18 days
          # straight and taught the bar's red count to be ignored.
          - alert: BackupStale
            expr: |
              time() - restic_backup_last_success_timestamp_seconds{repo="vps"} > 36 * 3600
              or time() - restic_backup_last_success_timestamp_seconds{repo="mediabox"} > 60 * 86400
            for: 15m
            labels:
              severity: critical
            annotations:
              summary: "No successful restic backup to {{ $labels.repo }} for {{ $value | humanizeDuration }}. Journal: journalctl --user -u restic-backups-{{ $labels.repo }}"

          # A repository that has never written a metric is not stale, it is
          # absent, and the rule above cannot see it.
          - alert: BackupMissing
            expr: absent(restic_backup_last_run_timestamp_seconds{repo="vps"}) or absent(restic_backup_last_run_timestamp_seconds{repo="mediabox"})
            for: 2d
            labels:
              severity: warning
            annotations:
              summary: "A restic repository has never reported a run. Check: systemctl --user list-timers 'restic-*'"

          - alert: FilesystemAlmostFull
            expr: filesystem_used_percent > 90
            for: 10m
            labels:
              severity: warning
            annotations:
              summary: "{{ $labels.mountpoint }} is {{ $value }}% full. Biggest dirs: du -xh -d1 / | sort -rh | head | Reclaim: nix-collect-garbage --delete-older-than 14d"

          - alert: FilesystemFull
            expr: filesystem_used_percent > 95
            for: 5m
            labels:
              severity: critical
            annotations:
              summary: "{{ $labels.mountpoint }} is {{ $value }}% full"
  '';

  systemd.user.services.node-exporter = {
    Unit = {
      Description = "Node Exporter (textfile only)";
    };
    Service = {
      ExecStart = "${pkgs.prometheus-node-exporter}/bin/node_exporter --collector.disable-defaults --collector.textfile --collector.textfile.directory=%h/.local/share/prometheus/textfile --web.listen-address=127.0.0.1:9100";
      Restart = "on-failure";
    };
    Install = {
      WantedBy = [ "default.target" ];
    };
  };

  systemd.user.services.blackbox-exporter = {
    Unit = {
      Description = "Blackbox Exporter";
    };
    Service = {
      ExecStart = "${pkgs.prometheus-blackbox-exporter}/bin/blackbox_exporter --config.file=%h/.config/prometheus/blackbox.yml --web.listen-address=127.0.0.1:9115";
      Restart = "on-failure";
      # The one exporter that parses input from the open internet: it fetches
      # whatever URL a target names, and runs as ch with the same reach over
      # $HOME as anything else, ~/.ssh included. So home becomes an empty
      # tmpfs and only its own config is bound back in. domain-exporter
      # deliberately gets none of this: it is a docker client, and the thing
      # that parses WHOIS runs inside the container.
      ProtectHome = "tmpfs";
      BindReadOnlyPaths = "%h/.config/prometheus";
      ProtectSystem = "strict";
      PrivateTmp = true;
      NoNewPrivileges = true;
      # AF_UNIX is not optional: Go's resolver reaches nscd over a unix socket,
      # and without it probes fail to resolve rather than fail to connect,
      # which reads like the target being down.
      RestrictAddressFamilies = "AF_UNIX AF_INET AF_INET6";
      RestrictNamespaces = true;
      LockPersonality = true;
      ProtectProc = "invisible";
    };
    Install = {
      WantedBy = [ "default.target" ];
    };
  };

  systemd.user.services.prometheus = {
    Unit = {
      Description = "Prometheus";
      After = [ "blackbox-exporter.service" ];
      # Prometheus reads its config and rules only at start, and a switch
      # restarts only units whose own file changed. Without these, a changed
      # rule waited for the next reboot: on 2026-11-23 BackupStale kept firing
      # on the old 7-day mediabox threshold hours after the switch.
      X-Restart-Triggers = [
        config.xdg.configFile."prometheus/prometheus.yml".source
        config.xdg.configFile."prometheus/rules.yml".source
      ];
    };
    Service = {
      ExecStart = "${pkgs.prometheus}/bin/prometheus --config.file=%h/.config/prometheus/prometheus.yml --storage.tsdb.path=%h/.local/share/prometheus --web.listen-address=127.0.0.1:9090";
      Restart = "on-failure";
    };
    Install = {
      WantedBy = [ "default.target" ];
    };
  };

  systemd.user.services.prom-system-health = {
    Unit.Description = "Collect system health metrics (systemd failures, disk usage) for Prometheus";
    Service = {
      Type = "oneshot";
      # The credential probes call gh and curl. Neither is on a unit's default
      # PATH and the user's nix profile is not either, so with no PATH the probes
      # once reported a logged-out account on a machine that was logged in. The
      # script now carries them itself (bin.nix wrapBin), so this unit pins none.
      ExecStart = "%h/.local/bin/prom-system-health";
    };
  };

  systemd.user.timers.prom-system-health = {
    Unit.Description = "Run prom-system-health every 5 minutes";
    Timer = {
      OnCalendar = "*:0/5";
      Persistent = true;
    };
    Install.WantedBy = [ "timers.target" ];
  };

  systemd.user.services.domain-exporter = {
    Unit = {
      Description = "Domain Expiry Exporter";
      # The daemon it talks to is now a user unit that starts with the session
      # rather than a system one that is up before login, so the ordering has
      # to be stated.
      After = [ "docker.service" ];
      Wants = [ "docker.service" ];
    };
    Service = {
      # The client must match the host daemon, so it cannot be a store path:
      # /run/current-system/sw/bin on NixOS, /usr/bin on Ubuntu. systemd
      # resolves the ExecStart binary itself against a fixed list of
      # directories and ignores the unit's own PATH, so a bare `docker` here
      # failed with status 203/EXEC on NixOS. Going through a shell makes the
      # lookup use the PATH below, which names both hosts' locations.
      # DOCKER_HOST is here rather than inherited: setSocketVariable exports it
      # from environment.extraInit, which login shells read and systemd units
      # do not. Without it this unit looks for a rootful socket that no longer
      # exists. %t is the unit's XDG_RUNTIME_DIR.
      Environment = "PATH=/run/current-system/sw/bin:/usr/bin:/bin DOCKER_HOST=unix://%t/docker.sock";
      # The 127.0.0.1 in the publish spec is load-bearing. A bare `-p 9222:9222`
      # writes a nat DNAT rule matching `! -i docker0`, so the port is reachable
      # from every interface, and the packet is then FORWARDed straight to the
      # container. networking.firewall only writes INPUT, so allowedTCPPorts
      # never sees it and cannot close it.
      ExecStart = ''${pkgs.bash}/bin/bash -c "exec docker run --rm --name domain-exporter -p 127.0.0.1:9222:9222 docker.io/caarlos0/domain_exporter"'';
      ExecStop = ''${pkgs.bash}/bin/bash -c "exec docker stop domain-exporter"'';
      Restart = "on-failure";
    };
    Install = {
      WantedBy = [ "default.target" ];
    };
  };

  systemd.user.services.copyq = {
    Unit = {
      Description = "CopyQ clipboard manager";
      # Same graphical-session ordering as flameshot below.
      After = [ "graphical-session.target" ];
      PartOf = [ "graphical-session.target" ];
    };
    Service = {
      ExecStart = "${pkgs.copyq}/bin/copyq";
      Restart = "on-failure";
      RestartSec = 10;
    };
    Install = {
      WantedBy = [ "graphical-session.target" ];
    };
  };

  # flameshot as a daemon, otherwise ctrl+c doesn't work for me (using X11, in
  # the source of this derivation I see USE_WAYLAND_CLIPBOARD=true .. maybe
  # relevant)
  systemd.user.services.flameshot = {
    Unit = {
      Description = "Flameshot";
      # Ordered after graphical-session.target rather than pulled by
      # default.target. NixOS's nixos-fake-graphical-session.target BindsTo
      # graphical-session.target for non-systemd-aware sessions like i3, so it
      # does become active - roughly a second after default.target. Starting
      # from default.target won that race every boot: Qt found no DISPLAY,
      # aborted with a coredump, and only came back on the RestartSec below.
      After = [ "graphical-session.target" ];
      PartOf = [ "graphical-session.target" ];
    };
    Service = {
      ExecStart = "${pkgs.flameshot}/bin/flameshot";
      Restart = "on-failure";
      RestartSec = 10;
    };
    Install = {
      WantedBy = [ "graphical-session.target" ];
    };
  };

  # flameshot.ini is owned by flameshot, which rewrites it from its config
  # window, so services.flameshot.settings (a read-only store symlink) would
  # break that. Assert only the keys that matter, like firefoxChrome does.
  # savePathFixed makes `flameshot gui`'s save go straight to savePath instead
  # of a file picker; Shift+Print's `full -p` never needed it.
  home.activation.flameshotSettings = lib.hm.dag.entryAfter [ "linkGeneration" ] ''
    fsIni="$HOME/.config/flameshot/flameshot.ini"
    mkdir -p "$(dirname "$fsIni")"
    ${pkgs.crudini}/bin/crudini --ini-options=nospace --set "$fsIni" General savePath "$HOME/sync/screenshots"
    ${pkgs.crudini}/bin/crudini --ini-options=nospace --set "$fsIni" General savePathFixed true
  '';

  systemd.user.services.elly = lib.mkIf ellyEnabled {
    Unit = {
      Description = "Elly - Github PR dashbaord";
    };
    Service = {
      # -notify forks notify-send, and xdg-open when a notification is
      # clicked; the wrapper carries both rather than a pinned PATH. The work
      # owners (comma-separated) live in a machine-local file, not in this
      # public repo; without it every owner notifies on every change.
      ExecStart = "${pkgs.writeShellScript "elly" ''
        export PATH=${lib.makeBinPath [ pkgs.libnotify pkgs.xdg-utils pkgs.gnugrep pkgs.coreutils ]}:$PATH
        config=''${XDG_CONFIG_HOME:-$HOME/.config}
        owners=$(cat "$config/elly/work-owners" 2>/dev/null || true)
        # Start on a row is claude-review's offer, sent by its tick
        exec ${pkgs.elly}/bin/elly "$@" -work-owners="$owners"
      ''} -db %h/.local/share/elly/elly.db -notify -page-url=http://elly.localhost:9876 -annotation-schemes=claude-review,claude-resume -health-sources=claude-review";
      Restart = "on-failure";
    };
    Install = {
      WantedBy = [ "default.target" ];
    };
  };
}
