import { linkInProject, matchesRevision, readRevision, revisionHref } from '../app/revision.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import { safeReview, authorizationTarget, issueURL, receiptLinks } from '../app/api.ts'

const origin = 'https://console.example'
const endpoints = {
  github: 'https://github.com/login/oauth/authorize',
  google: 'https://accounts.google.com/o/oauth2/v2/auth',
  microsoft: 'https://login.microsoftonline.com/12345678-1234-1234-1234-123456789012/oauth2/v2.0/authorize',
}

test('Sign-in and linking stay on the pinned provider and callback with S256', () => {
  for (const [provider, target] of Object.entries(endpoints)) {
    const u = new URL(target)
    u.search = new URLSearchParams({
      state: 'opaque',
      code_challenge: 'challenge',
      code_challenge_method: 'S256',
      response_type: 'code',
      client_id: 'example',
      redirect_uri: origin + '/api/v1/auth/' + provider + '/callback',
      ...(provider === 'github' ? {} : { nonce: 'challenge' }),
    }).toString()
    assert.equal(authorizationTarget(provider, u.href, origin), u.href)
    for (const change of [
      (a) => (a.hostname += '.' + 'example'),
      (a) => (a.username = 'other'),
      (a) => (a.protocol = 'http:'),
      (a) => a.searchParams.set('redirect_uri', origin + '/another'),
      (a) => a.searchParams.delete('state'),
      (a) => a.searchParams.append('state', 'unexpected'),
      (a) => a.searchParams.set('code_challenge_method', 'plain'),
      (a) => a.searchParams.delete('code_challenge'),
      (a) => a.searchParams.delete('client_id'),
      (a) => (a.pathname += '/extra'),
      (a) => (a.hash = 'new'),
    ]) {
      const copy = new URL(u)
      change(copy)
      assert.throws(() => authorizationTarget(provider, copy.href, origin))
    }
    if (provider !== 'github') {
      u.searchParams.delete('nonce')
      assert.throws(() => authorizationTarget(provider, u.href, origin))
    }
  }
})

test('Only canonical, revision-scoped readers can leave the inspector', () => {
  const parent = '/api/v1/workspaces/team/projects/project'
  for (const area of ['designs', 'proposals/request-1']) {
    const base = parent + '/tickets/PILOT-42/' + area + '/1/sha256:' + 'a'.repeat(64) + '/'
    for (const name of ['review.html', 'review.es.html', 'review-manifest.json']) {
      assert.equal(safeReview(base + name, parent), true)
      assert.equal(safeReview(base + name, parent + '2'), false)
    }
    for (const path of [
      '../review.html',
      '%2e%2e/review.html',
      'review.html?target=/',
      'review.html#html',
      'private.txt',
      'review.html/next',
    ])
      assert.equal(safeReview(base + path, parent), false)
  }
})

test('Tracker receipts deep-link only to the approved provider, tenant and issue', () => {
  for (const [target, provider, scope, number, tenant] of [
    ['https://github.com/org/example/issues/19', 'github', 'org/example', '19', ''],
    ['https://sample.atlassian.net/browse/DEMO-1', 'jira', 'DEMO', 'DEMO-1', 'sample'],
    ['https://linear.app/team/issue/TEAM-9', 'linear', 'team', 'TEAM-9', ''],
  ]) {
    assert.equal(issueURL(target, provider, scope, number, tenant), target)
    assert.equal(issueURL(target, provider, scope, number + '1', tenant), '')
    for (const other of [
      target + '?redirect=1',
      target + '#ref',
      target.replace('https://', 'https://test@'),
      target.replace('https:', 'http:'),
    ])
      assert.equal(issueURL(other, provider, scope, number, tenant), '')
  }
})

test('A CI link set is indivisible and stays on one authorized candidate run', () => {
  const root = 'https://github.com/obahamondev/Minka/'
  const run = root + 'actions/runs/9/'
  const c = 'a'.repeat(40)
  const observation = {
    source: 'operator_observation',
    ci: 'verified',
    passed: 3,
    receipt_digest: 'sha256:' + 'c'.repeat(64),
    candidate_sha: c,
    commit_url: root + 'commit/' + c,
    actions_url: run + 'attempts/2',
    build_url: run + 'job/11',
    qa_url: run + 'job/12',
  }
  assert.equal(receiptLinks(observation)?.Build, observation.build_url)
  for (const patch of [
    { candidate_sha: 'b'.repeat(40) },
    { ci: 'unverified' },
    { qa_url: observation.build_url },
    { build_url: root + 'actions/runs/1/job/11' },
    { actions_url: run + 'attempts/1?other' },
    { receipt_digest: null },
  ])
    assert.equal(receiptLinks({ ...observation, ...patch }), null)
})

test('A link pins workspace, project, ticket, revision, and digest without switching scope', () => {
  const data = {
    scope: { workspace: 'W', project: 'P', ticket: 'PILOT-42', revision: 1 },
    revision_digest: 'sha256:' + 'b'.repeat(64),
  }
  const url = revisionHref(data, 'board')
  const pin = readRevision(url)
  assert.ok(pin)
  assert.equal(pin.view, 'board')
  assert.equal(matchesRevision(pin, data), true)
  assert.equal(matchesRevision(pin, { ...data, revision_digest: 'sha256:' + 'e'.repeat(64) }), false)
  assert.equal(matchesRevision(pin, { ...data, scope: { ...data.scope, revision: 2 } }), false)
  const snap = { workspace: 'W', project: 'P', tickets: [{ ticket: 'PILOT-42', revision: 2 }] }
  assert.ok(linkInProject(pin, snap))
  for (const modified of [
    null,
    { ...snap, workspace: 'X' },
    { ...snap, project: 'NO' },
    { ...snap, tickets: [] },
  ])
    assert.equal(linkInProject(pin, modified), false)
  for (const bad of [
    url + '?',
    url + '\n',
    'https://example.test/' + url,
    url.replace('/1/', '/0/'),
    url.replace('/1/', '/9007199254740992/'),
    url.replace('/W/', '/../'),
    url.replace('/P/', '/A%2FB/'),
    url.replace('/board', '/publish'),
  ])
    assert.equal(readRevision(bad), null)
  assert.equal(readRevision(revisionHref(data, 'knowledge')).view, 'knowledge')
})
