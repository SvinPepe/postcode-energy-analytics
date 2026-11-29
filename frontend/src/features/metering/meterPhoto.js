import { authHeaders } from '../../api'

export const photoUploadLimit = 12 * 1024 * 1024
export const photoFormats = 'image/jpeg,image/png,image/webp,image/heic,image/heif,.heic,.heif'
export const localPhotoOrigin = ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname)

export async function meterPhoto(path, { method = 'GET', data, photo, ticket } = {}) {
  const headers = ticket ? { Authorization: `Bearer ${ticket}` } : authHeaders()
  if (data) headers['Content-Type'] = 'application/json'
  const response = await fetch(`/demo/meter-photo${path}`, {
    method,
    headers,
    body: photo || (data ? JSON.stringify(data) : undefined),
  })
  const result = await response.json().catch(() => null)
  if (!response.ok || !result) {
    const error = new Error(result?.message || 'Не удалось связаться с сервером. Попробуйте ещё раз.')
    error.status = response.status
    throw error
  }
  return result
}

export function phoneCaptureLink(origin, ticket) {
  try {
    const address = new URL(origin)
    if (!['http:', 'https:'].includes(address.protocol) || address.username || address.password) return ''
    return new URL(`/?meter-photo=1#${ticket}`, address.origin).href
  } catch {
    return ''
  }
}
