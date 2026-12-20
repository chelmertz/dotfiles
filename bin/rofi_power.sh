#!/usr/bin/env bash
set -euo pipefail

cmd=$(echo -e "lock screen\nshutdown\nsuspend (low power)\nreboot\nlog out" | rofi -p 'Session action' -dmenu)

lock() {
    ~/.local/bin/lock-screen
}

case $cmd in
    lock*)
        lock
        ;;
    shutdown)
        poweroff
        ;;
    suspend*)
        lock
        systemctl suspend
        ;;
    reboot)
        reboot
        ;;
    "log out")
        i3-msg 'exit'
        ;;
esac
