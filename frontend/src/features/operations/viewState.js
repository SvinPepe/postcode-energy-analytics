export const operationsPermission = (role, branches = []) =>
  JSON.stringify([role, branches.map(b => b.branch_id).sort()])

export function restoreOperationsView(saved, { role, branches = [], branch = '', month }) {
  const allowed = new Set(branches.map(b => b.branch_id))
  const defaults = {
    scope: allowed.has(branch) ? branch : '', status: '', query: '', view: 'journal',
    month, pickedDay: '', sortKey: 'urgency', sortDir: 'asc', page: 1,
  }
  if (!saved || saved.version !== 1 || saved.permission !== operationsPermission(role, branches)) return defaults
  if (saved.scope !== '' && !allowed.has(saved.scope)) return defaults
  const restoredMonth = typeof saved.month === 'string' && /^\d{4}-(0[1-9]|1[0-2])$/.test(saved.month) ? saved.month : month
  const day = typeof saved.pickedDay === 'string' ? saved.pickedDay : ''
  const parsedDay = new Date(day + 'T00:00:00Z')
  const validDay = day.startsWith(restoredMonth + '-') && /^\d{4}-\d{2}-\d{2}$/.test(day) &&
    Number.isFinite(parsedDay.getTime()) && parsedDay.toISOString().slice(0, 10) === day
  return {
    scope: saved.scope,
    status: ['', 'overdue', 'active', 'requested', 'assigned', 'in_progress', 'completed', 'cancelled'].includes(saved.status) ? saved.status : '',
    query: typeof saved.query === 'string' ? saved.query : '',
    view: ['journal', 'calendar', 'reminders'].includes(saved.view) ? saved.view : 'journal',
    month: restoredMonth, pickedDay: validDay ? day : '',
    sortKey: ['urgency', 'title', 'branch', 'assignee', 'status', 'due_date'].includes(saved.sortKey) ? saved.sortKey : 'urgency',
    sortDir: saved.sortDir === 'desc' ? 'desc' : 'asc',
    page: Number.isSafeInteger(saved.page) && saved.page > 0 ? saved.page : 1,
  }
}
