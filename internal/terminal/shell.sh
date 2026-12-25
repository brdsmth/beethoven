stty sane cols @COLS@ rows @ROWS@
tty > /tmp/.beethoven-term-@ID@
cat > /tmp/.beethoven-term-@ID@.rc <<'RC'
[ -f ~/.bashrc ] && . ~/.bashrc
set +H
PROMPT_COMMAND='printf "\033]133;D;%s\007" "$?"'
PS0='\e]133;C\a'
PS1='\[\e[1;34m\]\w\[\e[0m\] \$ \[\e]133;B\a\]'
RC
exec bash --rcfile /tmp/.beethoven-term-@ID@.rc -i
