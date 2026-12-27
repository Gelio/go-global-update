# bash completion for go-global-update.
#
# Based on the script of urfave/cli, which evaluates the words before the
# cursor as a command: a "#" there comments out the completion request and
# runs the command. This one passes the words as arguments, evaluating
# nothing.

__go-global-update_complete() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  local -a args=()
  local i n word join=0
  # Bash splits --flag=value at "=" (COMP_WORDBREAKS): join the pieces.
  for ((i = 1; i < COMP_CWORD; i++)); do
    word="${COMP_WORDS[i]}"
    n=${#args[@]}
    if ((join)); then
      args[n - 1]+="${word}"
      join=0
    elif ((n > 0)) && [[ "${word}" == "=" && "${args[n - 1]}" == -* && "${args[n - 1]}" != *=* ]]; then
      args[n - 1]+="="
      join=1
    else
      args+=("${word}")
    fi
  done
  n=${#args[@]}
  if ((n > 0)) && [[ "${cur}" == "=" && "${args[n - 1]}" == -* && "${args[n - 1]}" != *=* ]]; then
    # The cursor is right after --flag=: readline completes the empty word
    # after the "=".
    args[n - 1]+="="
    cur=""
  elif ((!join)) && [[ "${cur}" == -* ]]; then
    args+=("${cur}")
  fi

  local cmd="${COMP_WORDS[0]}"
  # The command as typed: expand a leading "~/" as the shell would have.
  # shellcheck disable=SC2088
  [[ "${cmd}" == "~/"* ]] && cmd="${HOME}/${cmd#"~/"}"

  COMPREPLY=()
  local line token
  while IFS= read -r line; do
    # A suggestion ends at the first ":" not escaped as "\:".
    token="${line//\\:/$'\x01'}"
    token="${token%%:*}"
    token="${token//$'\x01'/:}"
    if [[ -n "${token}" && "${token}" == "${cur}"* ]]; then
      COMPREPLY+=("${token}")
    fi
  done < <("${cmd}" ${args[@]+"${args[@]}"} --generate-shell-completion 2>/dev/null)
  return 0
}

complete -o bashdefault -o default -F __go-global-update_complete go-global-update
