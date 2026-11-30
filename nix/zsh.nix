{
  config,
  pkgs,
  lib,
  ...
}:
{
  # Powerlevel10k config file
  home.file.".p10k.zsh".source = ./p10k.zsh;

  # compinit -C never notices new completion functions, so drop the dump when
  # the profile changes - that is when new completions arrive. After installing
  # completions outside nix: rm ~/.cache/zcompdump-*
  home.packages = [ pkgs.hishtory ];

  # hishtory keeps its config and sqlite db in ~/.hishtory, which nix does not
  # manage. Without them the binary errors on every prompt hook, so create them
  # once. --offline because this account has never used the sync server, and an
  # init that contacted it would hand out a new device id for nothing.
  home.activation.hishtoryInit = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
    if [ ! -e "$HOME/.hishtory/.hishtory.config" ]; then
      $DRY_RUN_CMD ${pkgs.hishtory}/bin/hishtory init --offline --force
    fi
  '';

  home.activation.dropZcompdump = ''
    rm -f "$HOME"/.cache/zcompdump-*
  '';

  programs.zsh = {
    enable = true;

    plugins = [
      {
        name = "powerlevel10k";
        src = pkgs.zsh-powerlevel10k;
        file = "share/zsh-powerlevel10k/powerlevel10k.zsh-theme";
      }
      {
        name = "zsh-z";
        src = pkgs.zsh-z;
        file = "share/zsh-z/zsh-z.plugin.zsh";
      }
    ];

    history = {
      append = true;
      extended = true;
      ignoreDups = true;
      ignoreAllDups = true;
      share = true;
      path = "$HOME/.zsh_history";
      size = 10000;
      save = 10000;
    };

    autosuggestion = {
      enable = true;
      highlight = "fg=#888888"; # grey that should be visible on both light/dark
    };
    syntaxHighlighting.enable = true;

    # Ubuntu's /etc/zsh/zshrc runs compinit before ~/.zshrc gets a chance to
    # paint the p10k instant prompt, and it fought with completionInit below
    # over ~/.zcompdump: the two see different fpaths, so each rejected the
    # other's dump and rescanned ~1000 completion files. ~650 ms per shell.
    envExtra = "skip_global_compinit=1";

    # -C trusts the dump instead of rescanning fpath on every start. The dump
    # is per zsh version because /usr/bin/zsh (5.9, what ghostty starts) and
    # the nix zsh (5.9.2) share $HOME and would invalidate each other.
    completionInit = "autoload -U compinit && compinit -C -d $HOME/.cache/zcompdump-$ZSH_VERSION";

    shellAliases = {
      rm = "rm -i";
      cp = "cp -i";
      mv = "mv -i";

      fd = "fd --hidden --exclude '.git/'";
      g = "lazygit";
      ga = "git add -A ";
      gba = "git branch -vv --sort=-committerdate --all";
      gc = "git commit -v";
      gca = "git commit -av";
      gcaa = "git commit -a --amend --no-edit --date=now";
      gd = "git diff -M -w";
      gdd = "git diff -M -w --no-ext-diff";
      gdw = "git diff -M -w --word-diff --color-words";
      gds = "git diff --stat";
      gco = "git checkout ";
      gdc = "git diff --cached -M -w";
      gfa = "git fetch --all";
      gs = "git status --short --branch";
      gsp = "git-spinoff";
      gr = "git reflog --date=iso";
      gpre = "git tag -d prebase 2>/dev/null; git tag prebase; git log -n1 prebase";
      gp = "git pull";
      gls = "git log -M -w --stat --pretty=fuller --show-notes";
      gl = "git log -p -M -w --stat --pretty=fuller --show-notes";

      diff = "diff --color=auto";

      l = "ls --color=auto --group-directories-first -alhX --hyperlink=auto";
      ll = "ls --color=auto --group-directories-first -alhXtr --hyperlink=auto";
      l1 = "ls --color=auto -1";
      less = "less -iR --use-color";

      cdd = "cd ~/code/github/chelmertz/dotfiles";
      rg = "rg --hidden --smart-case --glob='!**/.git/**'";
      # bat theme is set dynamically via bat() function in initContent

      docker-ps = ''docker ps --format "{{.Status}}\t{{.Names}}\t{{.Ports}}" -a'';

      ml = "matchi-cli links";

      claude = "command claude --add-dir ~/code/matchi";
      ca = "command claude agents";
    };

    sessionVariables = {
      EDITOR = "nvim";
      VISUAL = "nvim";
      # sudoedit / sudo -e can't rely on PATH (sudoers env_reset strips it),
      # so point it at the absolute nix-profile path. Lets `sudoedit /etc/foo`
      # actually launch nvim instead of falling back to nano.
      SUDO_EDITOR = "/home/ch/.nix-profile/bin/nvim";
      TZ = "Europe/Stockholm";
      XDG_CONFIG_HOME = "$HOME/.config";
      GROFF_NO_SGR = "1";

      # navi cheatsheets
      NAVI_PATH = "$HOME/code/github/chelmertz/dotfiles/cheats";

      # sdkman
      SDKMAN_DIR = "$HOME/.sdkman";

      # bun
      BUN_INSTALL = "$HOME/.bun";

      # matchi
      MATCHI_GIT_REPO_PATH = "$HOME/code/matchi";
    };

    # Additional setopt commands not covered by history.*
    setOptions = [
      "HIST_SAVE_NO_DUPS"
      "HIST_REDUCE_BLANKS"
      "INC_APPEND_HISTORY_TIME"
      "interactive_comments"
    ];

    initContent = lib.mkMerge [
      # Powerlevel10k instant prompt - must be at the very top
      # A shell opened in a dir with an .envrc printed direnv's log after the
      # preamble, which p10k warns about. Loading the env first is p10k's own
      # recipe; home-manager's hook further down then finds nothing to report.
      (lib.mkBefore ''
        emulate zsh -c "$(${config.programs.direnv.package}/bin/direnv export zsh)"
        if [[ -r "''${XDG_CACHE_HOME:-$HOME/.cache}/p10k-instant-prompt-''${(%):-%n}.zsh" ]]; then
          source "''${XDG_CACHE_HOME:-$HOME/.cache}/p10k-instant-prompt-''${(%):-%n}.zsh"
        fi
      '')

      ''
              # PATH additions
              export PATH="$HOME/.local/bin:$HOME/.nix-profile/bin:$HOME/.maestro/bin:$BUN_INSTALL/bin:$HOME/bin:/usr/local/go/bin:$HOME/go/bin:$HOME/.emacs.d/bin:$HOME/.cargo/bin:$PATH"

              # Generated completions and hooks cost twice over: running the
              # tool, and zsh parsing a process substitution one byte at a time
              # (jj: 23ms to generate, 54ms to parse). Cache to a real file and
              # regenerate when the generating binary changes - store path for
              # nix-installed tools, mtime for cargo/go/apt ones.
              zmodload -F zsh/stat b:zstat
              _cached_source() {
                local cache=$HOME/.cache/zsh-generated/$1.zsh first stamp
                local -a mt
                shift
                (( $+commands[$1] )) || return 0
                zstat -A mt +mtime ''${commands[$1]}
                stamp="# ''${commands[$1]:A} $mt[1]"
                [[ -s $cache ]] && read -r first < $cache
                [[ $first == "$stamp" ]] || {
                  mkdir -p $cache:h
                  { print -r -- $stamp; "$@" } > $cache.new && mv -f $cache.new $cache || rm -f $cache.new
                }
                [[ -s $cache ]] && source $cache
              }

              # render man pages in colors
              export LESS_TERMCAP_mb=$'\e[1;32m'
              export LESS_TERMCAP_md=$'\e[1;32m'
              export LESS_TERMCAP_me=$'\e[0m'
              export LESS_TERMCAP_se=$'\e[0m'
              export LESS_TERMCAP_so=$'\e[01;33m'
              export LESS_TERMCAP_ue=$'\e[0m'
              export LESS_TERMCAP_us=$'\e[1;4;31m'

              # LS_COLORS: pick vivid theme based on current color scheme
              # affects ls, fd, and other tools that respect LS_COLORS
              _update_ls_colors() {
                local vivid_theme="molokai"
                local scheme
                scheme=$(gsettings get org.gnome.desktop.interface color-scheme 2>/dev/null)
                [[ "$scheme" != *dark* ]] && vivid_theme="modus-operandi"
                export LS_COLORS="$(vivid generate "$vivid_theme")"
              }
              _update_ls_colors

              # bat: pick theme based on current color scheme
              bat() {
                local theme="Monokai Extended"
                local scheme
                scheme=$(gsettings get org.gnome.desktop.interface color-scheme 2>/dev/null)
                [[ "$scheme" != *dark* ]] && theme="Monokai Extended Light"
                command bat --theme="$theme" --pager="less -RFi --incsearch" "$@"
              }

              # mf - man flag: search man pages for specific flags
              mf() {
                local cmd flag flags
                # programs.man.generateCaches in home.nix ensures man -k covers nix-managed pages
                _mf_manpages() { man -k . 2>/dev/null | awk '{gsub(/\([^)]*\)/,""); print $1}' | sort -u; }

                if [ -z "$1" ]; then
                  cmd=$( (awk '
                    NR==FNR { manpages[$0]=1; next }
                    { cmd=$1 }
                    cmd in manpages && !(cmd in seen) { print cmd; seen[cmd]=1 }
                  ' <(_mf_manpages) <(tail -50 "$HOME/.zsh_history" | sed -n 's/^: [0-9]*:[0-9]*;//p' | tac)
                  _mf_manpages) | awk '!seen[$0]++' |
                    fzf --prompt "command: " --preview 'man {} 2>/dev/null | col -bx | head -30')
                  [ -z "$cmd" ] && return
                else
                  cmd="$1"
                  shift
                fi

                if ! man -w "$cmd" &>/dev/null; then
                  echo "mf: no man page for '$cmd'" >&2
                  return 1
                fi

                if [ $# -eq 0 ]; then
                  flags=("''${(@f)$(man "$cmd" 2>/dev/null | col -bx | grep -oE '^\s+--?[a-zA-Z0-9][-a-zA-Z0-9_]*' | sed 's/^[[:space:]]*//' | sort -u |
                    fzf --multi --prompt "$cmd flags: " --preview "man $cmd 2>/dev/null | col -bx | grep -A5 -- {}")}")
                  [ -z "$flags" ] && return
                else
                  flags=("$@")
                fi

                for flag in "''${flags[@]}"; do
                  local expanded="man $cmd | col -bx | grep -A5 -- '$flag'"
                  print -s "$expanded"
                  echo "=== $flag ==="
                  eval "$expanded"
                  echo
                done
              }

              # Git functions
              gcf() {
                git commit -a --fixup "$*"
              }

              gt() {
                git tag --format='%(objectname)^{}' | git cat-file --batch-check | awk '$2=="commit" { print $1 }' | git log --stdin --author-date-order --no-walk --oneline --pretty=format:'%C(auto)%h%d%Creset %C(cyan)(%cr)%Creset %C(green)%cn <%ce>%Creset %s'
              }

              gb() {
                git branch --format='%(objectname)^{}' | git cat-file --batch-check | awk '$2=="commit" { print $1 }' | git -c pager.log=less log --stdin --author-date-order --no-walk --oneline --pretty=format:'%C(auto)%h%d%Creset %C(cyan)(%cr)%Creset %C(green)%cn <%ce>%Creset %s'
              }

              gf() {
                local author
                author=$1
                git log --no-merges --author="$author" --name-only --pretty=format:"" | sort -u
              }

              git-clone-github() {
                clone_url="$1"
                user=$(echo "$clone_url" | cut -d / -f4)
                project=$(echo "$clone_url" | cut -d / -f5 | sed 's/\.git$//')
                user_dir=~/code/github/"$user"
                mkdir -p "$user_dir"
                target_dir="$user_dir"/"$project"
                git clone "$clone_url" "$target_dir"
                cd "$target_dir"
                git remote rename origin upstream
              }

              # Git log format
              HASH="%C(always,yellow)%h%C(always,reset)"
              RELATIVE_TIME="%C(always,green)%ar%C(always,reset)"
              AUTHOR="%C(always,bold blue)%an%C(always,reset)"
              REFS="%C(always,red)%d%C(always,reset)"
              SUBJECT="%s"
              FORMAT="$HASH $RELATIVE_TIME{$AUTHOR{$REFS $SUBJECT"

              glp() {
                git log --graph --pretty="tformat:$FORMAT" $* | column -t -s '{' | less -XRS --quit-if-one-screen
              }

              gll() {
                git -c core.pager='less -p^commit.*$' log -p -M -w --stat --pretty=fuller --show-notes -- $(fd $*)
              }

              glf() {
                gl $(fd $*)
              }

              gtodo() {
                git grep -l TODO | xargs -n1 git blame -f -n -w | grep "$(git config user.name)" | grep TODO | sed "s/.\{9\}//" | sed "s/(.*)[[:space:]]*//" | sed "s/ \+/:/"
              }

              # File/directory utilities
              dump() {
                local dir="''${1:-.}"
                find $(echo "$dir" | sed -e 's#[^/]$#&/#') -type f | xargs head -n99 2>/dev/null | less -p '==> .* <==' --use-color --color=Skm
              }

              grony() {
                yq eval -o=p $*
              }

              e() {
                $EDITOR $*
              }

              cdt() {
                cd $(mktemp -d)
              }

              mk() {
                mkdir -p "$1" && cd "$1"
              }

              # One-off Claude session from any directory, in ~/p/m/inbox (work)
              # or ~/p/personal/inbox, the projects for tasks too small for their
              # own. Asks which, Enter meaning work; `c w` / `c p` skip the
              # question. A subshell, so the calling shell stays where it was;
              # the rest of the arguments go to claude (`c -r`, `c p -c`).
              c() {
                local ns key
                case $1 in
                  w) ns=m; shift ;;
                  p) ns=personal; shift ;;
                  *)
                    read -k1 "key?inbox: [w]ork (Enter) or [p]ersonal? "
                    print
                    case $key in
                      $'\n'|w) ns=m ;;
                      p) ns=personal ;;
                      *) print -u2 "c: no inbox for '$key'"; return 1 ;;
                    esac ;;
                esac
                (cd ~/p/$ns/inbox && claude "$@")
              }

              key() {
                xev -event keyboard | egrep -o 'keycode.*\)'
              }

              unz() {
                archive="$1"
                case "$archive" in
                  http*)
                    curl -O "$archive"
                esac
                cwd=$(pwd)
                if [ -f "$cwd/$archive" ]; then
                  tmpdir=$(mktemp -d)
                  cd "$tmpdir"
                  mv "$cwd/$archive" "$tmpdir"
                  case "$archive" in
                    *.tar.gz|*.tar|*.tgz)
                      tar -xf "$archive";;
                    *.zip)
                      unzip -q "$archive";;
                  esac
                  ls -alsh
                else
                  echo "Invalid archive: $archive"
                  return 1
                fi
              }

              x() {
                if [ $# -eq 0 ]; then
                  local choice
                  choice=$(fd --type f | fzf) || return
                  [ -n "$choice" ] && x "$choice"
                  return
                fi
                case $1 in
                  http*|*html)
                    xdg-open $1 2>/dev/null
                    wmctrl -a "Firefox"
                    ;;
                  *md)
                    mdpreview $1
                    ;;
                  *)
                    xdg-open $1
                    ;;
                esac
              }

              batt() {
                fd "$*" | xargs bat
              }

              treewc() {
                python3 -c "
        import os,sys
        d=sys.argv[1] if len(sys.argv)>1 else'.'
        def t(d,p='''):
         entries=sorted(e for e in os.listdir(d) if e not in ('.git','.direnv','node_modules','cdk.out','target','dist','__pycache__'))
         for i,e in enumerate(entries):
          f,l=os.path.join(d,e),i==len(entries)-1
          c='└── 'if l else'├── '
          if os.path.isdir(f):print(f'{p}{c}{e}/');t(f,p+('    'if l else'│   '))
          else:print(f'{p}{c}{e} ({sum(1 for _ in open(f,errors=\"ignore\"))} lines)')
        print(d+'/');t(d)
        " "''${1:-.}"
              }

              only_in_first() {
                grep -Fxvf <(tr -d '\r' < "$1") <(tr -d '\r' < "$2")
              }

              _cached_source navi navi widget zsh

              # z with fzf integration (z plugin loaded via programs.zsh.plugins)
              unalias z 2> /dev/null
              z() {
                [ $# -gt 0 ] && zshz "$*" && return
                cd "$(zshz -l 2>&1 | fzf --height 40% --nth 2.. --reverse --inline-info +s --tac --query "''${*##-* }" | sed 's/^[0-9,.]* *//')"
              }

              # pkill via fzf
              pk() {
                local pid
                if [[ "''${UID}" != "0" ]]; then
                  pid=$(ps -f -u ''${UID} | sed 1d | fzf -m | awk '{print $2}')
                else
                  pid=$(ps -ef | sed 1d | fzf -m | awk '{print $2}')
                fi

                if [[ "x$pid" != "x" ]]; then
                  echo $pid | xargs kill "-''${1:-9}"
                fi
                zle reset-prompt
              }

              alias vf='vim -c "lua vim.schedule(function() require(\"telescope.builtin\").find_files() end)"'

              # Keybinds
              bindkey -e  # emacs mode: enables Ctrl+A, Ctrl+E, etc.
              bindkey -r "^J"  # unbind ctrl+j (default: accept-line) to allow vscode to toggle terminal
              bindkey ";5C" forward-word
              bindkey ";5D" backward-word
              bindkey "^ " autosuggest-accept
              bindkey '^n' _navi_widget

              # Ctrl+Z to toggle fg
              function Resume {
                [[ "$(jobs | wc -l)" == "0" ]] && return
                fg
                zle push-input
                BUFFER=""
                zle accept-line
              }
              zle -N Resume
              bindkey "^Z" Resume

              # Edit current command in vim with Ctrl+X
              autoload -U edit-command-line
              zle -N edit-command-line
              bindkey "^X" edit-command-line

              # Completions
              compdef '_arguments "1:command:_command_names" "*:flag:"' mf # complete commands for mf
              compdef g='git'
              compdef _files pbcopy

              # gh completions
              source ~/code/github/chelmertz/dotfiles/zsh-scripts/_gh
              compdef _gh gh

              # jj (jujutsu) completions
              _cached_source jj jj util completion zsh

              # bun completions
              [ -s "/home/ch/.bun/_bun" ] && source "/home/ch/.bun/_bun"

              # sdkman
              [[ -s "$HOME/.sdkman/bin/sdkman-init.sh" ]] && source "$HOME/.sdkman/bin/sdkman-init.sh"

              # ~/.zsh-matchi was matchi-cli's generated zsh completion, written
              # by hand on gamma and never versioned. matchi-cli was a `go
              # install` binary in ~/go/bin that did not survive the move, so on
              # tau this sourced a file that will never exist. Dropped 2026-09-12
              # rather than shipping a stale generated file; if matchi-cli comes
              # back, generate the completion from the binary the way the jj
              # block above does.

              # hishtory. The config.zsh nixpkgs ships is byte-identical to the
              # one `hishtory install` used to write into ~/.hishtory, so the
              # store path replaces the imperative install entirely: the binary
              # comes from home.packages and ~/.hishtory holds only the config
              # and the database.
              #
              # Two calls in that file cost ~65ms per shell and both answers are
              # constant here: getColorSupport round-trips to the terminal and
              # always says 1, enable-control-r is true. Shadow them for the
              # duration of the source, everything else (including the
              # completion) falls through to the real binary.
              hishtory() {
                case "$*" in
                  getColorSupport) return 1 ;;
                  "config-get enable-control-r") print -r true ;;
                  *) command hishtory "$@" ;;
                esac
              }
              source ${pkgs.hishtory}/share/hishtory/config.zsh
              unfunction hishtory

              # Powerlevel10k config (theme loaded via plugins)
              [[ ! -f ~/.p10k.zsh ]] || source ~/.p10k.zsh

              export JAVA_TOOL_OPTIONS="-Xmx12G -XX:MaxMetaspaceSize=2G"
              export ANDROID_HOME=$HOME/Android/Sdk/

              showawsenv() {
                env | grep ^AWS_ | while read line; do echo "$line"; done
              }
              removeawsenv() {
                env | grep ^AWS_ | sed 's/=.*//' | while read line; do unset "$line"; done
              }
              startawssession() {
                removeawsenv
                aws-vault exec $1 -- env | grep ^AWS_ | while read line; do export "$line"; done
              }
              setawscredentials() {
                startawssession $1
                echo "[$1]" >~/.aws/credentials
                echo "aws_access_key_id=$AWS_ACCESS_KEY_ID" >>~/.aws/credentials
                echo "aws_secret_access_key=$AWS_SECRET_ACCESS_KEY" >>~/.aws/credentials
                echo "aws_session_token=$AWS_SESSION_TOKEN" >>~/.aws/credentials
              }

              # Work names live in the private-dotfiles clone and credentials in
              # a mode-600 file outside any repo; a missing one says so instead
              # of leaving variables silently unset.
              for f in ~/code/github/chelmertz/private-dotfiles/shrc ~/.config/secrets/work.env; do
                if [[ -r $f ]]; then source $f; else print -u2 "zshrc: $f missing, see private-dotfiles README"; fi
              done
              unset f
      ''
    ];
  };

  # fzf with zsh integration
  programs.fzf.enableZshIntegration = true;

  # nix-shell / nix develop drop into zsh instead of bash
  programs.nix-your-shell = {
    enable = true;
    enableZshIntegration = true;
  };
}
