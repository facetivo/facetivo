import { monaco } from '../../lib/monacoCore'

monaco.languages.register({ id: 'promql' })
monaco.languages.setLanguageConfiguration('promql', {
  comments: { lineComment: '#' },
  brackets: [['{', '}'], ['[', ']'], ['(', ')']],
})
monaco.languages.setMonarchTokensProvider('promql', {
  tokenizer: {
    root: [
      [/#.*$/, 'comment'],
      [/\b(?:by|without|on|ignoring|group_left|group_right|bool|offset|and|or|unless)\b/, 'keyword'],
      [/\b(?:sum|avg|count|min|max|topk|bottomk|quantile|stddev|stdvar|count_values|group)\b/, 'keyword'],
      [/[a-zA-Z_][a-zA-Z0-9_:]*(?=\s*\()/, 'type.identifier'],
      [/(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?(?:ms|s|m|h|d|w|y)?\b/, 'number'],
      [/"(?:[^"\\]|\\.)*"/, 'string'],
      [/'(?:[^'\\]|\\.)*'/, 'string'],
      [/`[^`]*`/, 'string'],
      [/[{}\[\]()]/, '@brackets'],
      [/[+\-*/%^=<>!~@]+/, 'operator'],
      [/[a-zA-Z_:][a-zA-Z0-9_:]*/, 'identifier'],
    ],
  },
})
