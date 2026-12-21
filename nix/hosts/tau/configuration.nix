# tau: ThinkPad X1 Carbon Gen 12, NixOS. This is the layer Ubuntu provided on
# gamma — the X session, keyd, Docker, printing, audio, and the desktop apps
# that came from apt, PPAs and .deb repositories. Everything user-level stays
# in home.nix and is applied separately with `home-manager switch`.
#
# The design notes for this file are outside the repository, at
# ~/p/m/new-laptop/docs/history/tau-nixos-design.md, because they inventory the
# machine and this repository is public.
{ config, lib, pkgs, ... }:
{
  # ── Boot ────────────────────────────────────────────────────────────────
  # Secure Boot must be OFF in firmware. Ubuntu booted through a signed shim;
  # systemd-boot has no signed loader without lanzaboote, which is out of
  # scope for this baseline.
  boot.loader.systemd-boot.enable = true;
  # Unset means unlimited, and the ESP is only pruned when a switch runs after
  # nix-gc has dropped the profile links. Between those two the menu carries
  # entries pointing at collected store paths. Each distinct kernel costs ~60M
  # of the 1G ESP, so a bump that moves nixpkgs-stable weekly needs a bound
  # that does not depend on timer ordering.
  boot.loader.systemd-boot.configurationLimit = 10;
  boot.loader.efi.canTouchEfiVariables = true;
  boot.initrd.systemd.enable = true;
  # The default 6.18 kernel (.64 and .66) warns "refcount_t: addition on 0;
  # use-after-free" in i915's intel_frontbuffer_queue_flush during Dota 2,
  # alongside GPU hangs that froze the desktop (2026-12-07/08). 7.3.7 still
  # warns (2026-12-09), so this is no fix for it; latest stays because the
  # GPU held 1300-1850 MHz in Dota on 7.3.7 against 300-700 on 6.18.
  # 7.3.8 still hangs (2026-12-15, also with the GPU capped at 1500 MHz and
  # with picom stopped), so 6.12 LTS is on trial against those hangs.
  # 6.12.117 with GuC 70.53 still hung (2026-12-17); 6.12.122 with GuC 70.83
  # ran ~13 h of Dota without one (2026-12-17 to 19). An xe-driver trial
  # (d7dc044) was reverted unapplied to keep this setup.
  boot.kernelPackages = pkgs.linuxPackages_6_12;
  # 6.12.123 left the laptop panel black after login, with no external
  # monitor (2026-12-21); 6.12.122 on the same panel was fine. Panel Self
  # Refresh is the suspect ("Selective fetch area calculation failed in pipe
  # A"), so it is off on trial.
  boot.kernelParams = [ "i915.enable_psr=0" ];

  # ── Identity ────────────────────────────────────────────────────────────
  # home-manager resolves homeConfigurations."ch@tau" from this name. Change it
  # and a bare `home-manager switch` falls back to "ch", gamma's Ubuntu
  # configuration, with no error.
  networking.hostName = "tau";

  time.timeZone = "Europe/Stockholm";
  i18n.defaultLocale = "en_US.UTF-8";
  # gamma's /etc/default/locale: English messages, Swedish everything else.
  i18n.extraLocaleSettings = {
    LC_ADDRESS = "sv_SE.UTF-8";
    LC_IDENTIFICATION = "sv_SE.UTF-8";
    LC_MEASUREMENT = "sv_SE.UTF-8";
    LC_MONETARY = "sv_SE.UTF-8";
    LC_NAME = "sv_SE.UTF-8";
    LC_NUMERIC = "sv_SE.UTF-8";
    LC_PAPER = "sv_SE.UTF-8";
    LC_TELEPHONE = "sv_SE.UTF-8";
    LC_TIME = "sv_SE.UTF-8";
  };
  console.keyMap = "sv-latin1";

  # The LUKS passphrase is typed in the initrd, and there the Swedish layout
  # was not being applied: nixpkgs puts systemd-vconsole-setup.service,
  # loadkeys and the sv-latin1 keymap into the initrd, but nothing starts the
  # unit. Its trigger upstream is systemd's 90-vconsole.rules, which is not
  # among the 14 udev rules the initrd ships, and every other unit only orders
  # itself After= it. Without this the prompt takes the kernel's built-in US
  # layout, so any passphrase containing a character that moves between the
  # two layouts would be untypeable at boot.
  boot.initrd.systemd.services.systemd-vconsole-setup.wantedBy = [ "sysinit.target" ];

  # ── Storage ─────────────────────────────────────────────────────────────
  # A file, not a partition: resizing is editing this number. Sized for memory
  # pressure only, since hibernate is out of scope and it need not hold RAM.
  swapDevices = [
    {
      device = "/var/lib/swapfile";
      size = 8 * 1024;
    }
  ];

  # zram swaps into compressed RAM, so faulting a page back in costs
  # microseconds instead of a read from the swapfile. With the swapfile alone,
  # every spike (nix-daemon peaked at 8.3G on top of a ~17G desktop) left GBs of
  # idle tabs and terminals on disk, and switching back to one stalled the
  # whole UI while it paged in: 6.6G sat in the swapfile on 2026-10-14 with
  # 13G free. Priority 5 beats the swapfile's -2, so it is only the overflow.
  zramSwap.enable = true;

  # The firmware's balanced profile caps sustained package power (PL1,
  # intel-rapl-mmio:0 long_term) at 10 W, and the Meteor Lake iGPU shares that
  # budget: on 2026-12-04 it held the GPU at 450-500 MHz, below its 800 MHz
  # floor, with throttle_reason_pl1 set, and typing in ghostty lagged.
  # performance sets PL1 to 40 W and typing was smooth all afternoon. The
  # firmware still drops PL1 to 12 W near 90 C. performance was dropped once,
  # on 2026-10-14, because short spikes spun the fan up; this is a trial of
  # living with that. USB-C power from the monitor counts as AC.
  services.tlp.settings.PLATFORM_PROFILE_ON_AC = "performance";

  # nixpkgs enables systemd-oomd by default, but the service monitors nothing
  # until a slice sets ManagedOOMMemoryPressure=kill, and none did. That is why
  # it sat idle through the freeze on 2026-09-27: a mutation run drove the
  # machine into a thrash livelock, journald logged "Under memory pressure,
  # flushing caches" every second for a minute, input events were dropped, and
  # a hard reboot was the only way out. `journalctl -b -1 -u systemd-oomd` for
  # that boot holds two startup lines and nothing else, and there is no
  # oom-kill line either: allocation never failed, so the kernel's own OOM
  # killer had no trigger. The machine simply stopped making progress.
  #
  # These two make oomd watch the cgroups that can do that. User slices cover
  # the desktop session and anything started from a terminal; the root slice
  # covers system.slice, where nix builds run. Per systemd.resource-control(5),
  # a cgroup over its limit means oomd "will select a descendant cgroup and
  # send SIGKILL to all of the processes under it" — so one runaway dies
  # instead of the machine stalling. The module's limit is 80% pressure, over
  # the 30s in oomd.conf. nixpkgs notes Fedora enables this same pair.
  #
  # This is the backstop, not the first line: `bin/capped` caps what it wraps,
  # and oomd catches everything launched outside it.
  systemd.oomd.enableRootSlice = true;
  systemd.oomd.enableUserSlices = true;

  # ── X session ───────────────────────────────────────────────────────────
  # gamma runs exactly this: gdm3 starting the i3 xsession. GDM rather than
  # lightdm because it is what gamma has and it handles fingerprint login.
  services.xserver.enable = true;
  services.xserver.windowManager.i3.enable = true;
  services.displayManager.gdm.enable = true;
  services.displayManager.defaultSession = "none+i3";
  # .i3/config also runs `setxkbmap -layout se -variant nodeadkeys`, which
  # covers keyboards that appear after the session starts. This covers the
  # greeter. The two must stay equal.
  services.xserver.xkb.layout = "se";
  services.xserver.xkb.variant = "nodeadkeys";

  # GDM starts the NixOS `none+i3` session, whose script reads no shell rc and
  # no ~/.profile, so nothing sourced home-manager's session variables: i3 ran
  # with TERMINAL, XCURSOR_THEME and the gsettings schema path unset, and
  # without ~/.local/bin on PATH. Every bare-name call to a script there failed
  # from inside the session — rofi's modi, mod+1..8 project switching, the bar
  # scripts — while the same command worked fine in a terminal, because a login
  # shell does source them. Ubuntu papered over this by having GDM read
  # ~/.profile, which its libglib/desktop packages populate.
  # ~/.local/bin on PATH for every session. Sourcing home-manager's session
  # vars below is not enough: the NixOS session wrapper sets PATH again
  # afterwards and drops what that file prepended, exactly as it does with
  # XDG_DATA_DIRS. Without this, every i3 binding naming a script by bare name
  # fails — mod+space and mod+n among them — while the same command works in a
  # terminal, because a login shell does source it.
  environment.localBinInPath = true;

  services.xserver.displayManager.sessionCommands = ''
    if [ -f "$HOME/.nix-profile/etc/profile.d/hm-session-vars.sh" ]; then
      . "$HOME/.nix-profile/etc/profile.d/hm-session-vars.sh"
    fi
  '';
  services.libinput.enable = true;

  # Monitors, rearranged on hotplug instead of by hand. pkgs.autorandr ships a
  # udev rule on ACTION=="change", SUBSYSTEM=="drm" that starts
  # autorandr.service, and that trigger is the half gamma never had: its three
  # profiles sat in ~/.config/autorandr for years while every actual layout
  # change still went through arandr.
  #
  # The profiles themselves are deliberately not declared here. autorandr keys
  # a profile on the monitor's EDID, and an EDID carries that unit's serial
  # number, which this repository is public and should not carry. They stay in
  # ~/.config/autorandr, a plain local directory since 2026-09-29; nix/home.nix
  # seeds it and logs to the journal when it is empty. Nothing backs it up, and
  # losing it costs one hotplug per monitor to re-learn.
  services.autorandr = {
    enable = true;
    # Match a saved profile on EDID rather than on output name. This same Dell
    # came up as DP-3 straight into a USB-C port and as DP-1 through the dock
    # on one morning, and an output-name match would have missed one of them.
    matchEdid = true;
    # An unfamiliar monitor still gets a layout rather than none: outputs side
    # by side, laptop first. autorandr-learn replaces it with the real one.
    defaultTarget = "horizontal";
    hooks.postswitch = {
      # The rofi picker ends by restoring the keyboard repeat rate. A hotplug
      # switch has to do the same, or plugging a monitor in silently drops it. autorandr --batch runs hooks in the
      # user's session but not through a login shell, so PATH is set here.
      "10-restore-session" = ''
        export PATH="$HOME/.nix-profile/bin:$HOME/.local/bin:$PATH"
        xset r rate 200 25
      '';
      # First plug of any monitor lands on defaultTarget above, which puts the
      # laptop left of the external and ignores their differing heights. This
      # applies the arrangement actually wanted and saves it as a profile, so
      # the second plug matches on EDID and this hook does nothing.
      "20-learn-unknown" = ''
        exec $HOME/.local/bin/autorandr-learn
      '';
      # X11 carries one global DPI, so docking between the 109 dpi ultrawide
      # and the 162 dpi laptop panel leaves one of them wrong. The script
      # restarts i3 and dunst on a change; open windows keep the old value.
      "30-dpi" = ''
        exec $HOME/.local/bin/autorandr-dpi
      '';
    };
  };
  # Never rearrange screens under the lock screen. With the monitors blanked
  # while locked (bin/lock-screen), waking the external one is a hotplug, and
  # on 2026-12-21 the resulting switch's DPI hook restarted i3 behind i3lock:
  # every window and the bar came back drawn on top of it, input still
  # grabbed, contents readable. The same applies after resume, which this unit
  # also runs on. lock-screen runs the skipped switch itself after unlock.
  systemd.services.autorandr.serviceConfig.ExecCondition =
    "${pkgs.bash}/bin/bash -c '! ${pkgs.procps}/bin/pgrep -x \"i3lock(-color)?\"'";
  # nixos-hardware's 12th-gen module hardcodes "TPPS/2 Synaptics TrackPoint",
  # but this machine (21KC005XMX) reports "TPPS/2 Elan TrackPoint" in
  # /proc/bus/input/devices. The module builds a udev rule matching
  # ATTR{name}, so with the wrong name every trackpoint setting silently does
  # nothing — including emulateWheel, which is middle-button scrolling.
  # nixpkgs' own option documentation notes newer ThinkPads use the Elan name.
  hardware.trackpoint.device = lib.mkForce "TPPS/2 Elan TrackPoint";

  # keyd remaps below evdev, so keylog (keylogger/) sees the real Esc and
  # Ctrl rather than the synthesised ones an X-level remap produces. This must
  # stay equal to keyd/default.conf, gamma's copy of the same rule.
  services.keyd = {
    enable = true;
    keyboards.default = {
      ids = [ "*" ];
      settings.main.capslock = "overload(control, esc)";
    };
  };

  # ── Audio, Bluetooth, printing ──────────────────────────────────────────
  services.pipewire = {
    enable = true;
    alsa.enable = true;
    alsa.support32Bit = true;
    # .i3/config binds the volume keys to pactl and several i3blocks scripts
    # call it, so the PulseAudio interface has to be present.
    pulse.enable = true;
  };

  # The radio stays off until the i3blocks bluetooth icon is clicked, which
  # powers it on and connects the headphones; disconnecting powers it off.
  hardware.bluetooth = {
    enable = true;
    powerOnBoot = false;
  };

  # HP Color LaserJet MFP M281fdw, found over the network.
  services.printing = {
    enable = true;
    drivers = [ pkgs.hplip ];
    # cups-browsed turns a printer advertisement from the network into a local
    # queue built out of attributes the advertiser supplied — the 2024 CVE
    # chain wrote executable directives into the generated PPD and they ran on
    # the first job sent to that queue. It also keeps cupsd resident, which
    # defeats startWhenNeeded (already true). Print dialogs find DNS-SD
    # printers through avahi and cupsd's driverless backend without it; on the
    # two occasions a year this matters, `lpadmin` by address is the fallback.
    browsed.enable = false;
  };
  services.avahi = {
    enable = true;
    nssmdns4 = true;
    openFirewall = true;
    # Deliberately not publishing. It was on so `tau.local` resolved from
    # gamma without chasing a DHCP address, but the same broadcast hands this
    # laptop's name and addresses to everyone on an office LAN, which is the
    # reconnaissance step of the breach that prompted all this. Discovery
    # (nssmdns4, for the printer) is outbound and stays.
  };

  # ── Login ───────────────────────────────────────────────────────────────
  # Wires fingerprint into GDM, which is what gamma's gdm-fingerprint PAM
  # file did. Enrolment is imperative: fprintd-enroll, after first boot. The
  # option enables it in every PAM stack, though, so the next block narrows it.
  services.fprintd.enable = true;

  # ...but not at the login screen. A fingerprint login hands pam_gnome_keyring
  # no password, so the login keyring stays locked, and every gh call from a
  # timer (review rounds, obsidian-poll, the credential probe) waits on an
  # unlock prompt. On 2026-11-23 that prompt fired before X was up,
  # gcr-prompter died with "cannot open display", and the daemon never asked
  # again: three hours of hung gh calls reading as HTTP 401. Typing the
  # password once per boot unlocks everything; polkit keeps the reader.
  programs.dconf.profiles.gdm.databases = [{
    settings."org/gnome/login-screen".enable-fingerprint-authentication = false;
  }];

  # ...but only there and in polkit-1. pam_fprintd is `sufficient` and lands
  # ahead of pam_unix everywhere else, where it blocks for its whole 30s
  # timeout before any password prompt appears. Ordering it after pam_unix
  # fixes that first prompt but still charges the 30s on every failed
  # password, so a typo costs 32s before the retry prompt (measured). Docked,
  # the reader is out of reach and typing is faster, so it is dropped here
  # rather than reordered. i3lock could never have used it anyway: it buffers
  # the password and calls pam_authenticate only on Enter, so nothing asks
  # PAM until a key is pressed.
  #
  # polkit-1 keeps the reader, and keeps it first: that is how 1Password does
  # system auth, and the reader is the point there. gdm-password needs nothing
  # either, being a substack of `login`, which the gdm module already keeps
  # fprintd out of; GDM runs gdm-fingerprint alongside it, not before it.
  security.pam.services = lib.genAttrs [
    "chfn" "chpasswd" "chsh" "cups" "groupadd" "groupdel" "groupmems"
    "groupmod" "i3lock" "i3lock-color" "passwd" "runuser" "runuser-l" "sshd"
    "su" "sudo" "systemd-run0" "systemd-user" "useradd" "userdel" "usermod"
    "vlock" "xlock"
  ] (_: { fprintAuth = false; });

  # The D-Bus secret service. Ubuntu supplied it through its GNOME session, and
  # without it there is nowhere for libsecret clients to keep anything: `gh`
  # stores its token here (gamma's reports "(keyring)"), so on a machine
  # without it gh either refuses or falls back to plaintext in hosts.yml.
  #
  # This one line is enough for GDM too. It puts pam_gnome_keyring into the
  # `login` stack, and /etc/pam.d/gdm-password is nothing but a substack of
  # `login`, so the keyring unlocks on a graphical login as well; setting
  # enableGnomeKeyring on gdm-password as well produces a byte-identical
  # system and was removed.
  #
  # A fingerprint login cannot unlock it: the reader yields no password to
  # derive the key from. That is why GDM no longer offers one (fprintd above).
  services.gnome.gnome-keyring.enable = true;

  # ── Network ─────────────────────────────────────────────────────────────
  networking.networkmanager.enable = true;

  # Blocks network-online.target until a connection is routable, which cost
  # 3.96s of a 7.8s userspace boot. docker.service is the only thing that
  # wants it here and dockerd does not need a routable network to start.
  systemd.services.NetworkManager-wait-online.enable = false;
  networking.firewall = {
    enable = true;
    allowedTCPPorts = [ 22 ];
  };

  # Needed for the nixos-anywhere install and for rsync from gamma. Keys only:
  # this laptop leaves the house.
  services.openssh = {
    enable = true;
    settings = {
      PasswordAuthentication = false;
      KbdInteractiveAuthentication = false;
      PermitRootLogin = "prohibit-password";
    };
  };

  # The rootful daemon is gone, not merely unused: its socket is root by
  # another name for anyone in the `docker` group, and leaving it running
  # while the group is empty is a loaded gun with the safety on. Images under
  # /var/lib/docker are orphaned by this and re-pull into ~/.local/share/docker.
  virtualisation.docker.enable = false;

  # Runs beside the rootful daemon rather than replacing it: DOCKER_HOST picks
  # which socket a shell talks to, so `unset DOCKER_HOST` is a complete
  # rollback without a rebuild. The point of the exercise is dropping `ch` from
  # the `docker` group — that group owns a socket that will bind-mount / into a
  # privileged container, so it is root by another name — but the group and the
  # rootful daemon only come off once the Testcontainers suites are green
  # against this one.
  virtualisation.docker.rootless = {
    enable = true;
    setSocketVariable = true;
    # Containers are started by the daemon, not by the `docker run` client, so
    # `capped docker run ...` caps only the client and each container lands in
    # its own unlimited scope. On 2026-10-30 a CDK deploy bundling Lambdas
    # (one `go build` container each) drove load to 31 with IO pressure at 72%
    # while the go tests beside it sat correctly under `capped`.
    daemon.settings.cgroup-parent = "containers.slice";
  };
  # Shared by every container, with bin/capped's limits; see its header for
  # why MemoryMax and never MemoryHigh. No E-core pinning: user@.service is
  # not delegated cpuset, so AllowedCPUs would silently do nothing.
  systemd.user.slices.containers.sliceConfig = {
    CPUQuota = "400%";
    CPUWeight = 20;
    MemoryMax = "12G";
    MemorySwapMax = 0;
    IOWeight = 20;
  };

  # ── Users ───────────────────────────────────────────────────────────────
  users.users.ch = {
    isNormalUser = true;
    shell = pkgs.zsh;
    # gamma's groups minus lpadmin, lxd and sambashare, which were unused.
    # video is for brightnessctl without sudo, input for keylog reading
    # /dev/input/event*. `docker` is absent on purpose: that group can mount /
    # into a privileged container, so it is indistinguishable from wheel
    # without the password. Rootless dockerd replaces it.
    extraGroups = [
      "wheel"
      "video"
      "input"
      "networkmanager"
    ];
    # This repository is public, so no credential appears in it. The file is
    # root-owned and 0600, seeded during the install with nixos-anywhere's
    # --extra-files; generate it with `mkpasswd -m yescrypt`. If it is missing
    # at boot the account is locked rather than open, which is the right way
    # to fail.
    hashedPasswordFile = "/etc/local/passwd-ch";
  };
  # No authorizedKeys here either. sshd reads ~/.ssh/authorized_keys by
  # default, and ~/.ssh arrives with the data migration, which tau initiates
  # as a pull from gamma and so needs no inbound access first. Root gets no
  # keys at all: nixos-anywhere authenticates against the installer, not the
  # installed system.

  # Registers zsh as a login shell. The configuration itself is home-manager's.
  programs.zsh.enable = true;

  # ── Nix ─────────────────────────────────────────────────────────────────
  # On gamma these live in /etc/nix/nix.conf, root-owned, because
  # home-manager's nix.settings writes the *user* nix.conf, which the daemon
  # ignores for all of them. Here they are just options.
  nix.settings = {
    experimental-features = [
      "nix-command"
      "flakes"
    ];
    # root is trusted unconditionally by NixOS; naming it here only produced a
    # duplicate entry in the generated nix.conf.
    trusted-users = [ "ch" ];
    auto-optimise-store = true;
    # gamma set 8 on 16 threads. The Gen 12 has fewer; revisit after `lscpu`.
    max-jobs = 6;
  };
  # The user profile keeps its own gc timer in home.nix with the same policy.
  nix.gc = {
    automatic = true;
    dates = "weekly";
    randomizedDelaySec = "45min";
    options = "--delete-older-than 14d";
  };

  # ── Unattended upgrades ─────────────────────────────────────────────────
  # Firefox and the kernel come from this config, so the security-relevant half
  # of the machine is the half nix-bump only reaches when someone runs it.
  #
  # operation = "boot" stages the new generation as the default boot entry
  # without activating it: nothing restarts under a running session, and a bad
  # build is backed out by picking the previous entry in the menu. The cost is
  # that it only lands on reboot.
  #
  # The flake is the pushed ref, not ~/code/..., because a root timer pointed at
  # a working tree builds whatever is uncommitted there. This makes main
  # deploy-on-push for tau.
  #
  # --update-input re-resolves nixpkgs-stable, which this system is built from,
  # instead of reading the committed lock: that lock only moves when nix-bump
  # runs. Every other input stays locked. --recreate-lock-file re-locked all of
  # them, and root failed every run from 2026-10 to 2026-11 fetching the private
  # git+ssh inputs (sift, private-dotfiles) that this system never evaluates; a
  # locked input that is never used is never fetched. nix refuses to write a
  # lock back to a remote flake and errors rather than ignoring it, hence
  # --no-write-lock-file.
  #
  # upgrade = false drops the --upgrade the module would otherwise append. It
  # means `nix-channel --update`, and there are no channels here.
  system.autoUpgrade = {
    enable = true;
    operation = "boot";
    flake = "github:chelmertz/dotfiles?dir=nix";
    flags = [
      "--update-input"
      "nixpkgs-stable"
      "--no-write-lock-file"
    ];
    upgrade = false;
    # nix-gc.timer is weekly at midnight; keep the build off the same slot.
    dates = "Sun 04:00";
    randomizedDelaySec = "45min";
    # A laptop is usually off at 04:00 on Sunday. Without this the run is
    # simply skipped and the machine never upgrades.
    persistent = true;
  };

  # ── Foreign package formats ─────────────────────────────────────────────
  # An AppImage expects an FHS root and will not start on NixOS without this.
  # binfmt makes ./foo.AppImage work directly, as it does elsewhere.
  programs.appimage = {
    enable = true;
    binfmt = true;
  };
  # maestro, bun and rustup install prebuilt, dynamically linked binaries into
  # $HOME. Without a loader at /lib64/ld-linux-x86-64.so.2 they fail to start;
  # this provides one. hishtory used to belong here and no longer does: it
  # comes from nixpkgs via nix/zsh.nix, so nothing of it is prebuilt.
  programs.nix-ld.enable = true;
  # Flatpak exists here for exactly one application: Sober, the Roblox player,
  # which VinegarHQ ships only as a flatpak. nixpkgs has no `sober`, and its
  # `vinegar` is not a substitute — that bootstraps Roblox *Studio*, a
  # different program. gamma ran Sober the same way.
  #
  # This declares the runtime, not the app. Flatpak keeps its remotes and
  # installed apps in mutable state that NixOS does not manage, so after a
  # switch the app itself is two imperative commands, once:
  #
  #   flatpak remote-add --if-not-exists flathub \
  #     https://dl.flathub.org/repo/flathub.flatpakrepo
  #   flatpak install flathub org.vinegarhq.Sober
  #
  # Making that declarative needs a third-party flake (nix-flatpak), which is
  # not worth a new input for one game. The portal half is already satisfied:
  # xdg.portal below and programs.dconf are what flatpak GUI apps need.
  services.flatpak.enable = true;

  # ── Applications Ubuntu supplied ────────────────────────────────────────
  programs.firefox = {
    enable = true;
    # Unload least-recently-used tabs (idle at least 10 min) instead of letting
    # them push the desktop into swap. Off by default on Linux. The threshold is
    # MemAvailable as a percentage of RAM: 25% of 30G starts unloading below
    # ~7.7G available, well before the kernel would swap. A tab reloads when
    # next selected; about:unloads lists the order and what got unloaded.
    preferences = {
      "browser.tabs.unloadOnLowMemory" = true;
      "browser.low_commit_space_threshold_percent" = 25;
    };
  };
  programs._1password.enable = true;
  programs._1password-gui = {
    enable = true;
    polkitPolicyOwners = [ "ch" ];
  };
  programs.steam.enable = true;
  # For Steam launch options: render a game at a low resolution and upscale it
  # to the 3440x1440 ultrawide, which the iGPU cannot drive at native size.
  programs.gamescope.enable = true;

  environment.systemPackages = with pkgs; [
    # From a .deb repository and a PPA respectively.
    code-cursor
    emacs

    # i3 session glue. Ubuntu pulled these in as dependencies of its i3
    # metapackage and home-manager installs none of them, but .i3/config calls
    # every one by name. polkit_gnome is deliberately absent: home.nix appends
    # its exec as an absolute store path, so the agent comes from the
    # home-manager closure and a copy here would be dead weight.
    i3lock
    xss-lock
    networkmanagerapplet
    xorg.xset
    xorg.setxkbmap
    # For pactl only; the server is pipewire.
    pulseaudio

    # bin/rofi_timer.sh plays bell.oga and complete.oga from this theme.
    sound-theme-freedesktop

    docker-compose
    git

    # The schemas themselves; the session variable above points at them.
    gsettings-desktop-schemas
  ];

  # gsettings schemas, at the system level. home-manager can only prepend to
  # XDG_DATA_DIRS from its own session-vars file, and the NixOS session wrapper
  # sets XDG_DATA_DIRS again afterwards, dropping it: the running session had
  # TERMINAL from that file but no schema path, so `gsettings get` answered
  # "No schemas installed" and the i3blocks light/dark toggle silently failed.
  # Declared here it is part of the session environment before any wrapper runs.
  # nixpkgs nests schemas one level deeper than the share/glib-2.0/schemas that
  # XDG_DATA_DIRS is searched for, hence the long path.
  environment.sessionVariables.XDG_DATA_DIRS = [
    "${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name}"
  ];

  # dconf's GIO module, on GIO_EXTRA_MODULES for the whole session. Schemas
  # alone (above) let GLib read the light/dark preference; without this module
  # it cannot write one. GLib falls back to an in-process memory backend that
  # accepts every write, exits 0 and discards it, so `gsettings set` looked
  # like it worked while dconf never moved. Ubuntu ran this module by default
  # through its GNOME session; nothing here declared it, and `dconf read`
  # returned nothing on tau because no write had ever landed.
  programs.dconf.enable = true;

  # xdg-desktop-portal, which gamma had from apt and this file never declared.
  # ghostty's `theme = "dark:...,light:..."` follows the portal's
  # org.freedesktop.appearance color-scheme, not gsettings directly, so with no
  # portal on the bus the terminal could not follow the toggle even once the
  # write above landed. Electron apps read the same interface.
  xdg.portal = {
    enable = true;
    extraPortals = [ pkgs.xdg-desktop-portal-gtk ];
    # XDG_CURRENT_DESKTOP is i3, and the GTK backend declares UseIn=gnome only,
    # so without naming a default the Settings interface is not exposed at all.
    # nix/home.nix writes the same preference into
    # ~/.config/xdg-desktop-portal/i3-portals.conf for gamma, where the portal
    # comes from apt; declared here as well so tau does not depend on a
    # home-manager file having been activated first.
    config.i3.default = [ "gtk" ];
  };

  # nix/fonts.nix installs the coding and UI faces into the user profile but no
  # colour emoji, which rofimoji needs, and no metric-compatible fallbacks,
  # which LibreOffice and the web expect.
  fonts.packages = with pkgs; [
    noto-fonts-color-emoji
    dejavu_fonts
    liberation_ttf
  ];

  hardware.graphics.enable = true;
  services.fwupd.enable = true;

  # The first release installed on this machine. Never bump it on an existing
  # install: it selects state-format compatibility, not package versions.
  system.stateVersion = "26.05";
}
