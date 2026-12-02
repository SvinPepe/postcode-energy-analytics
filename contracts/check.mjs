import assert from 'node:assert/strict'
import { example, operations, request, response } from './validation.mjs'
response('branchCustomFields', await example('custom-fields'))
for (const item of await example('branch-efficiency')) response('branchEfficiency', item)
request('saveCustomFieldValue', {value:'9007199254740993.01'})
request('saveCustomFieldValue', {value:false})
request('saveCustomFieldValue', {value:null})
request('assistantChatAsk', await example('assistant-page-context'))

const [aSep, aOct, bSep, bOct] = await example('water-calculations')
for (const row of [
  aSep,
  aOct,
  bSep,
  bOct,
  ...(await example('incomplete-calculations')),
])
  response('calculation', row)
const cents = (value) => Math.round(Number(value) * 100)
assert.equal(cents(aOct.cost_rub) - cents(aSep.cost_rub), 5292)
assert.equal(bOct.quantity, '28')
const [alert] = response('alerts', await example('alerts'))
assert.equal(alert.calculation_id, bOct.calculation_id)
const recommendation = await example('alert-recommendation')
request('alertRecommendation', {})
request('alertRecommendation', recommendation.request)
assert.equal(response('alertRecommendation', recommendation.llm).source, 'llm')
assert.equal(response('alertRecommendation', recommendation.rules).source, 'rules')
assert.equal(recommendation.rules.answer, alert.recommendation)
assert.deepEqual(
  alert.signals.map((s) => s.expected_quantity),
  ['20', '23'],
)
assert.equal(
  cents(alert.priority_rub),
  Math.min(...alert.signals.map((s) => cents(s.excess_cost_rub))),
)
const work = response('requestWork', await example('work-requested'))
assert.deepEqual(work.original_basis, alert)
assert.equal(work.assignee, null)
assert.equal(work.due_date, null)
assert.equal(
  request('requestWork', await example('work-request')).alert_id,
  alert.alert_id,
)
request('assignWork', await example('assignment'))
request('recordReading', await example('reading'))
response('listPhotos', await example('photos'))
for (const card of await example('branch-cards')) response('branch', card)
const overview = response('analyticsOverview', await example('analytics-overview'))
const network = response('networkAnalytics', await example('network'))
assert.equal(network.level, 'object')
assert.equal(network.rows[0].index, '163.00')
assert.equal(network.summary.assessed_count, 1)
const tile = operations.get('networkMapTile')
assert.equal(tile.responses[200].content['image/png'].schema.contentMediaType, 'image/png')
for (const { status, body } of await example('network-tile-errors')) response('networkMapTile', body, status)
assert.equal(overview.rows[0].metrics[0].quantity_per_visitor, '0.035')
assert.equal(overview.rows[0].priority_rub, '302.40')
assert.equal(overview.rows[0].rank, 1)
const admin = await example('admin')
const { branch_id, ...branchInput } = admin.branch
request('adminCreateBranch', admin.branch)
request('adminUpdateBranch', branchInput)
response('adminBranch', { branch_id, ...branchInput })
response('adminCreateBranch', admin.branch, 201)
for (const { unit, ...meter } of admin.meters) {
  request('adminRegisterMeter', meter)
  response('adminRegisterMeter', { ...meter, unit }, 201)
}
request('adminSetBranchAccess', { branch_ids: [] })
response('adminSetBranchAccess', { ...admin.user, branch_ids: [] })
response('adminUsers', [admin.user])
for (const { id, ...fields } of Object.values(admin.catalog)) {
  request('adminCreateCatalogEntry', { id, ...fields })
  request('adminUpdateCatalogEntry', fields)
}
const { tariff_id, ...tariffInput } = admin.tariff
request('adminCreateTariff', admin.tariff)
request('adminUpdateTariff', tariffInput)
response('adminCreateTariff', { ...admin.tariff, unit: 'м³' }, 201)
response('adminTariffs', [{ tariff_id, ...tariffInput, unit: 'м³' }])
const metering = await example('metering')
response('branchMeteringResources', metering.resources)
request('recordMeterEvent', metering.event)
response('importReadingsReport', metering.report)
response('calculation', { ...bOct, meters: [{ ...bOct.meters[0], counter_events: [metering.event] }] })
console.log(
  'OpenAPI и примеры сетевой сводки, карточек, расчётов А/Б, замера, заявки и административных форм прошли проверку.',
)

const plannedWork = await example('operations')
request('planWork', plannedWork.input)
response('planWork', plannedWork.work)
request('transitionWork', plannedWork.transition)
const workspace = await example('assistant-workspace')
response('assistantSettings', workspace.settings)
request('assistantSaveSettings', workspace.settings)
response('assistantActions', [workspace.action])
response('assistantConfirm', {...workspace.action, status:'applied', result:plannedWork.work})
const clarify = await example('clarifications')
request('requestClarification', clarify.request)
response('requestClarification', clarify.item)
response('clarifications', [clarify.item])
response('networkClarifications', [clarify.item])
request('resolveClarification', clarify.resolve)
response('resolveClarification', clarify.item)
request('resolveClarificationByKey', clarify.resolve)
response('resolveClarificationByKey', clarify.item)
