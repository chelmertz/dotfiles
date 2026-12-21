#!/usr/bin/env bash
set -euo pipefail

cmd=$(echo -e "lock screen\nshutdown\nsuspend (low power)\nreboot\nlog out" | rofi -p 'Session action' -dmenu)

# xss-lock (started by i3) runs ~/.local/bin/lock-screen on a logind lock
# request and before suspend, so neither action calls the locker directly.

case $cmd in
    lock*)
        loginctl lock-session
        ;;
    shutdown)
        poweroff
        ;;
    suspend*)
        systemctl suspend
        ;;
    reboot)
        reboot
        ;;
    "log out")
        i3-msg 'exit'
        ;;
esac
