#!/bin/sh
# TPM entry point. Re-sourcing only replaces a prefix binding we own.
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
key=$(tmux show-option -gqv @aimux-key)
key=${key:-A}
old=$(tmux show-option -gqv @aimux-bound)
binding() {
    tmux list-keys -T prefix "$1" 2>/dev/null || true
}
if [ -n "$old" ] && [ "$old" != "$key" ]; then
    case "$(binding "$old")" in
        *" switch-client -T aimux") tmux unbind-key -T prefix "$old" ;;
    esac
    tmux set-option -gu @aimux-bound
fi
[ "$key" != off ] || exit 0
case "$(binding "$key")" in
    ""|*" switch-client -T aimux") ;;
    *) tmux display-message "AIMux prefix key $key already bound. Set @aimux-key to a free key."
       exit 0 ;;
esac
tmux source-file "$root/keys.tmux.conf"
tmux bind-key -T prefix "$key" switch-client -T aimux
tmux set-option -g @aimux-bound "$key"
