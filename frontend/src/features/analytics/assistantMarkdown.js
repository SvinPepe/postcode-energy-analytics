import MarkdownIt from 'markdown-it'

// No model-supplied HTML or remote image requests. Markdown text tokens are
// escaped by the renderer, including any names substituted from the directory.
const md = new MarkdownIt({ html: false, breaks: true, linkify: false })
md.disable('image')
md.validateLink = (url) => /^https?:\/\//i.test(url)
// Keep wide comparisons scrollable without squeezing words or the whole page.
md.renderer.rules.table_open = () =>
  '<div class="answer-table-scroll" role="region" aria-label="Таблица в ответе" tabindex="0"><table>\n'
md.renderer.rules.table_close = () => '</table></div>\n'
const linkOpen =
  md.renderer.rules.link_open ||
  ((tokens, i, options, env, self) => self.renderToken(tokens, i, options))
md.renderer.rules.link_open = (tokens, i, options, env, self) => {
  tokens[i].attrSet('rel', 'noreferrer noopener')
  tokens[i].attrSet('target', '_blank')
  return linkOpen(tokens, i, options, env, self)
}
const labels = {
  '[calculation]': '[Расчёт расхода]',
  '[alerts]': '[Основания отклонений]',
  '[works]': '[Работы и сроки]',
  '[network]': '[Обзор ресурсов]',
  '[branches]': '[Доступные отделения]',
  possible_effect: 'возможный эффект',
  own_history: 'собственная история',
  similar_branches: 'похожие отделения',
}
export function renderAnswer(text, branches = []) {
  const tokens = md.parse(String(text), {})
  for (const block of tokens)
    for (const token of block.children || []) {
      if (!['text', 'code_inline'].includes(token.type)) continue
      for (const [key, label] of Object.entries(labels))
        token.content = token.content.split(key).join(label)
      for (const branch of branches) {
        if (token.content === branch.branch_id) token.content = branch.name
      }
    }
  return md.renderer.render(tokens, md.options, {})
}
