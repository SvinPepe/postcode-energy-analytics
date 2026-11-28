import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { readFile } from 'node:fs/promises'
import assert from 'node:assert/strict'

const require = createRequire(
  new URL('../frontend/package.json', import.meta.url),
)
const SwaggerParser = require('@apidevtools/swagger-parser')
const Ajv = require('ajv/dist/2020').default
const addFormats = require('ajv-formats')
const ajv = new Ajv({ allErrors: true })
addFormats(ajv)
const file = fileURLToPath(new URL('openapi.yaml', import.meta.url))
export const spec = await SwaggerParser.validate(file)
export async function example(name) {
  return JSON.parse(
    await readFile(
      new URL('examples/' + name + '.json', import.meta.url),
      'utf8',
    ),
  )
}
export const operations = new Map()
for (const [path, routes] of Object.entries(spec.paths))
  for (const [method, operation] of Object.entries(routes)) {
    operations.set(operation.operationId, {
      path,
      method: method.toUpperCase(),
      ...operation,
    })
  }
export function check(schema, value, label) {
  const validate = ajv.compile(schema)
  assert.ok(validate(value), label + ' · ' + ajv.errorsText(validate.errors))
  return value
}
export function response(id, value, status = 200) {
  return check(
    operations.get(id).responses[status].content['application/json'].schema,
    value,
    id + ' ' + status,
  )
}
export function request(id, value) {
  return check(
    operations.get(id).requestBody.content['application/json'].schema,
    value,
    id + ' request',
  )
}
