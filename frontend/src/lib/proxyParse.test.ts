import { describe, expect, it } from 'vitest'
import { parseProxy } from './proxyParse'

describe('parseProxy', () => {
  it.each([
    ['socks5://user:p%40ss@10.0.0.1:1080', { type: 'socks5', host: '10.0.0.1', port: 1080, username: 'user', password: 'p@ss' }],
    ['socks5h://proxy.example:9050/', { type: 'socks5', host: 'proxy.example', port: 9050 }],
    ['http://proxy.example', { type: 'http', host: 'proxy.example' }],
    ['https://u:p@proxy.example:3128', { type: 'http', host: 'proxy.example', port: 3128, username: 'u', password: 'p' }],
    ['proxy.example:3128', { host: 'proxy.example', port: 3128 }],
    ['u:p@proxy.example:3128', { host: 'proxy.example', port: 3128, username: 'u', password: 'p' }],
    ['1.2.3.4:8000:login:pa:ss', { host: '1.2.3.4', port: 8000, username: 'login', password: 'pa:ss' }],
    ['[::1]:1080', { host: '::1', port: 1080 }],
  ])('%s', (input, want) => {
    expect(parseProxy(input)).toEqual(want)
  })

  it.each(['', 'proxy.example', 'ftp://h:1', 'h:99999', 'h:abc', 'a b:1', 'h:1:2'])('rejects %j', (input) => {
    expect(parseProxy(input)).toBeNull()
  })
})
