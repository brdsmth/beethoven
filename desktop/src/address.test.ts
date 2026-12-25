import { expect, test } from 'bun:test';
import { LOCAL, destination, newSignIn, partition, serverName, serverOrigin, signInCode } from './address';

test('serverOrigin', () => {
  for (const [typed, want] of [
    ['beethoven.example.com', 'https://beethoven.example.com'],
    [' https://beethoven.example.com/#/s/abc ', 'https://beethoven.example.com'],
    ['http://10.0.0.5:7070', 'http://10.0.0.5:7070'],
    ['localhost:7070', 'http://localhost:7070'],
    ['127.0.0.1:7171', 'http://127.0.0.1:7171'],
    ['127.0.0.1.example.com', 'https://127.0.0.1.example.com'],
    ['host.example.com:8443', 'https://host.example.com:8443'],
  ]) expect(serverOrigin(typed)).toBe(want);
  for (const bad of ['', '   ', 'not a host', 'file:///etc/passwd', 'ftp://example.com']) expect(() => serverOrigin(bad)).toThrow();
});

test('serverName', () => {
  expect(serverName(LOCAL)).toBe('This computer');
  expect(serverName('https://b.example.com')).toBe('b.example.com');
});

test('servers on one host keep separate storage', () => {
  expect(partition('http://127.0.0.1:7070')).not.toBe(partition('http://127.0.0.1:7171'));
  expect(partition(LOCAL)).toStartWith('persist:');
});

test('destination', () => {
  const at = 'https://b.example.com';
  expect(destination(at + '/api/sessions/1/artifacts/2', at)).toBe('server');
  expect(destination('https://github.com/a/b/pull/1', at)).toBe('browser');
  expect(destination('http://b.example.com/', at)).toBe('browser');
  expect(destination('https://b.example.com.evil.com/', at)).toBe('browser');
  expect(destination('mailto:a@example.com', at)).toBe('browser');
  for (const url of ['file:///etc/passwd', 'javascript:alert(1)', 'beethoven://signed-in?code=x', 'smb://host/share', 'about:blank', ''])
    expect(destination(url, at)).toBe('nowhere');
});

test('signInCode', () => {
  expect(signInCode('beethoven://signed-in?code=a-b_c')).toBe('a-b_c');
  for (const link of ['beethoven://signed-in', 'beethoven://other?code=x', 'https://signed-in?code=x', '--flag', '']) expect(signInCode(link)).toBeUndefined();
});

test('newSignIn', () => {
  const a = newSignIn(), b = newSignIn();
  expect(a.challenge).toMatch(/^[\w-]{43}$/); // what the server accepts
  expect(a.verifier).not.toBe(b.verifier);
});
