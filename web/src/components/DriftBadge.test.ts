import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import DriftBadge from './DriftBadge.vue'

function badgeText(type: string): string {
  return mount(DriftBadge, { props: { type } }).find('.drift-badge').text().trim()
}

describe('DriftBadge config computed', () => {
  it('image-digest-drift → drift class + Digest drift label', () => {
    const w = mount(DriftBadge, { props: { type: 'image-digest-drift' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--drift')
    expect(badgeText('image-digest-drift')).toBe('Digest drift')
  })

  it('image-drift → same as image-digest-drift', () => {
    const w = mount(DriftBadge, { props: { type: 'image-drift' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--drift')
  })

  it('rollback-detected → rollback class', () => {
    const w = mount(DriftBadge, { props: { type: 'rollback-detected' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--rollback')
    expect(badgeText('rollback-detected')).toBe('Rollback detected')
  })

  it('rollback → same as rollback-detected', () => {
    const w = mount(DriftBadge, { props: { type: 'rollback' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--rollback')
  })

  it('unmanaged-resource → unmanaged class', () => {
    const w = mount(DriftBadge, { props: { type: 'unmanaged-resource' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--unmanaged')
    expect(badgeText('unmanaged-resource')).toBe('Unmanaged')
  })

  it('unmanaged → same as unmanaged-resource', () => {
    const w = mount(DriftBadge, { props: { type: 'unmanaged' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--unmanaged')
  })

  it('agent-offline → agent class', () => {
    const w = mount(DriftBadge, { props: { type: 'agent-offline' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--agent')
    expect(badgeText('agent-offline')).toBe('Agent offline')
  })

  it('orphaned-compose-container → orphaned class', () => {
    const w = mount(DriftBadge, { props: { type: 'orphaned-compose-container' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--orphaned')
    expect(badgeText('orphaned-compose-container')).toBe('Orphaned container')
  })

  it('orphaned → same as orphaned-compose-container', () => {
    const w = mount(DriftBadge, { props: { type: 'orphaned' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--orphaned')
  })

  it('unknown type → unmanaged class and label is the type string', () => {
    const w = mount(DriftBadge, { props: { type: 'some-custom-drift' } })
    expect(w.find('.drift-badge').classes()).toContain('drift-badge--unmanaged')
    expect(badgeText('some-custom-drift')).toBe('some-custom-drift')
  })
})
