# bash completion for go-global-update.
#
# Based on the script of urfave/cli, which evaluates the words before the
# cursor as a command: a "#" there comments out the completion request and
# runs the command. This one passes the words as arguments, evaluating
# nothing.

# __go-global-update_dequote sets __go_global_update_word to $1 without its
# quotes and backslash escapes. It expands nothing.
__go-global-update_dequote() {
  local s="$1" out="" q="" ch i
  for ((i = 0; i < ${#s}; i++)); do
    ch="${s:i:1}"
    if [[ "${q}" == "'" ]]; then
      if [[ "${ch}" == "'" ]]; then q=""; else out+="${ch}"; fi
    elif [[ "${q}" == '"' ]]; then
      if [[ "${ch}" == '"' ]]; then
        q=""
      elif [[ "${ch}" == "\\" ]] && ((i + 1 < ${#s})); then
        case "${s:i+1:1}" in
          '"' | "\\" | '$' | '`')
            i=$((i + 1))
            out+="${s:i:1}"
            ;;
          *) out+="${ch}" ;;
        esac
      else
        out+="${ch}"
      fi
    elif [[ "${ch}" == "'" || "${ch}" == '"' ]]; then
      q="${ch}"
    elif [[ "${ch}" == "\\" ]] && ((i + 1 < ${#s})); then
      i=$((i + 1))
      out+="${s:i:1}"
    else
      out+="${ch}"
    fi
  done
  __go_global_update_word="${out}"
}

__go-global-update_complete() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  local -a args=()
  local i n word glue=0 __go_global_update_word
  # Bash splits words at the "=" and ":" of COMP_WORDBREAKS, as in
  # --output=go-template=... or a path with ":": join the pieces.
  for ((i = 1; i < COMP_CWORD; i++)); do
    word="${COMP_WORDS[i]}"
    n=${#args[@]}
    if ((n > 0)) && [[ "${word}" =~ ^[=:]+$ ]]; then
      args[n - 1]+="${word}"
      glue=1
      continue
    fi
    __go-global-update_dequote "${word}"
    if ((glue)); then
      args[n - 1]+="${__go_global_update_word}"
    else
      args+=("${__go_global_update_word}")
    fi
    glue=0
  done
  n=${#args[@]}
  if ((n > 0)) && [[ "${cur}" =~ ^[=:]+$ ]]; then
    # The cursor is right after the "=" of --flag=: readline completes the
    # empty word after it.
    args[n - 1]+="${cur}"
    cur=""
  elif ((!glue)) && [[ "${cur}" == -* ]]; then
    __go-global-update_dequote "${cur}"
    args+=("${__go_global_update_word}")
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
