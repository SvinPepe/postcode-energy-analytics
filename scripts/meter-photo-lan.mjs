import http from 'node:http'
import { isIPv4 } from 'node:net'

const [host, listenPort = '18084', appPort = '8080'] = process.argv.slice(2)
if (!isIPv4(host || '') || !/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(host)) {
  console.error('Укажите локальный IPv4-адрес компьютера, порт для телефона и порт приложения.')
  process.exit(1)
}

http.createServer((request, response) => {
  const url = new URL('http://localhost' + request.url)
  const isCapture = url.pathname === '/demo/meter-photo/capture'
  const isPage = url.pathname === '/' && url.searchParams.get('meter-photo') === '1'
  const isAsset = /^\/assets\/[\w.-]+$/.test(url.pathname)
  const allowed = (request.method === 'GET' && (isPage || isAsset || isCapture)) ||
    (request.method === 'POST' && isCapture)
  if (!allowed) {
    response.writeHead(404).end()
    return
  }
  const headers = Object.fromEntries(
    ['authorization', 'content-type', 'content-length', 'accept'].filter((key) => key in request.headers)
      .map((key) => [key, request.headers[key]]),
  )
  const forwarded = http.request({
    hostname: '127.0.0.1', port: Number(appPort), path: url.pathname + url.search,
    method: request.method, headers,
  }, (upstream) => {
    response.writeHead(upstream.statusCode, upstream.headers)
    upstream.pipe(response)
  })
  forwarded.on('error', () => {
    if (!response.headersSent) response.writeHead(502)
    response.end()
  })
  request.on('aborted', () => forwarded.destroy())
  request.pipe(forwarded)
}).listen(Number(listenPort), host, () => {
  const origin = `http://${host}:${listenPort}`
  console.log(`Мобильный адрес: ${origin}`)
  console.log(`Откройте кабинет: http://localhost:${appPort}/?photo-origin=${encodeURIComponent(origin)}`)
})
