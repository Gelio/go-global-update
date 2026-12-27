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
  # $2 is the word being completed, up to the cursor.
  local cur="${2-${COMP_WORDS[COMP_CWORD]}}"
  local -a args=()
  local i n word rest before pos=0 adjacent glue=0 prev="" __go_global_update_word
  # Bash also splits words at the "=", ":" and "@" of COMP_WORDBREAKS, as in
  # --output=go-template=... or a path with ":". Join a piece to the one
  # before when nothing separates them in COMP_LINE and either is one of
  # those.
  for ((i = 0; i <= COMP_CWORD; i++)); do
    word="${COMP_WORDS[i]}"
    rest="${COMP_LINE:pos}"
    before="${rest%%"${word}"*}"
    # An empty word being typed starts where the line ends.
    [[ -z "${word}" ]] && before="${rest}"
    adjacent=0
    if [[ "${before}" != "${rest}" ]]; then
      [[ -z "${before}" && ${i} -gt 0 ]] && adjacent=1
      pos=$((pos + ${#before} + ${#word}))
    fi
    if ((adjacent)) && [[ "${word}" =~ ^[=:@]+$ || "${prev}" =~ ^[=:@]+$ ]]; then
      glue=1
    else
      glue=0
    fi
    prev="${word}"
    ((i == COMP_CWORD)) && continue
    n=${#args[@]}
    __go-global-update_dequote "${word}"
    if ((glue && n > 0)); then
      args[n - 1]+="${__go_global_update_word}"
    else
      args+=("${__go_global_update_word}")
    fi
  done
  n=${#args[@]}
  if ((glue && n > 0)); then
    if [[ "${cur}" =~ ^[=:@]+$ ]]; then
      # The cursor is right after the "=" of --flag=: readline completes
      # the empty word after it.
      args[n - 1]+="${cur}"
      cur=""
    fi
    # Otherwise the word being typed continues the last argument, such as
    # the value after --flag=, which the flag before it already says.
  elif [[ "${cur}" == -* ]]; then
    __go-global-update_dequote "${cur}"
    args+=("${__go_global_update_word}")
  fi

  # The first argument is the command, which bash may have split too.
  args=(${args[@]+"${args[@]:1}"})

  # $1 is the command as typed, unexpanded. Run what the shell would run:
  # go-global-update from PATH when typed bare, or an absolute path, or one
  # under ~/, without shell syntax. A relative path could name another file
  # once an earlier "cd" on the line runs, so suggest nothing for it, and
  # the shell suggests file names.
  COMPREPLY=()
  local cmd="$1" re='^/[A-Za-z0-9._+@:=/-]*$'
  # shellcheck disable=SC2088
  if [[ "${cmd}" == "~/"* && -n "${HOME}" ]]; then
    cmd="${HOME}/${cmd#"~/"}"
  fi
  if [[ "${cmd}" != go-global-update ]] && [[ "${cmd##*/}" != go-global-update || ! "${cmd}" =~ ${re} ]]; then
    return 0
  fi

  # The suggestions match the word without its quotes, as in --output="j.
  local line token match
  __go-global-update_dequote "${cur}"
  match="${__go_global_update_word}"
  while IFS= read -r line; do
    # A suggestion ends at the first ":" not escaped as "\:".
    token="${line//\\:/$'\x01'}"
    token="${token%%:*}"
    token="${token//$'\x01'/:}"
    if [[ -n "${token}" && "${token}" == "${match}"* ]]; then
      COMPREPLY+=("${token}")
    fi
  # The completion flag goes first: a go-global-update too old to know it
  # then rejects it and runs nothing, where it would take it at the end for
  # a binary name.
  done < <("${cmd}" --generate-shell-completion ${args[@]+"${args[@]}"} 2>/dev/null)
  return 0
}

complete -o bashdefault -o default -F __go-global-update_complete go-global-update
