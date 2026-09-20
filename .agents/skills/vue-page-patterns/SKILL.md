---
name: vue-page-patterns
description: >
  How a Runhold page is built and tested: the one mocking rule that keeps every
  frontend test honest (never re-declare a query-key factory in vi.mock), the
  committed per-file line budget, and the composable-first split for detail pages.
  Apply to any web/**/*.test.ts that mocks an @/api/* module, and when adding or
  editing anything under web/src/pages/ or web/src/components/detail/. Complements
  the generic vue-testing-best-practices skill, which owns Vitest and Vue Test Utils
  technique.
---

# Vue Page Patterns — runhold

Three rules, each earned. The generic Vue skills cover technique; this one covers what this
codebase does differently and why.

§1 applies to **every** frontend test that mocks an `@/api/*` module, wherever it lives —
`pages/`, `components/`, `composables/`, `layouts/`. §2 and §3 are about pages.

---

## 1. Never re-declare a query-key factory in `vi.mock`

Every API module exports its keys as a factory built from a shared root:

```ts
export const workloadKeys = {
  all: ['workloads'] as const,
  list: (params?: ListWorkloadsParams) => [...workloadKeys.all, 'list', params ?? {}] as const,
  detail: (id: string) => [...workloadKeys.all, 'detail', id] as const,
}
```

A page test that mocks the module and hand-writes those keys has forked the cache's addressing
scheme:

```ts
// Don't. The literals match today and nothing keeps them matching.
vi.mock('@/api/workloads', () => ({
  workloadKeys: {
    all: ['workloads'],
    list: (params?: unknown) => ['workloads', 'list', params ?? {}],
    detail: (id: string) => ['workloads', 'detail', id],
  },
  getWorkload: vi.fn().mockResolvedValue(workloadFixture),
}))
```

Add a segment to the real factory, normalize a parameter differently, or namespace the root, and
the mock keeps answering the old shape. Every test still passes — against a key the application no
longer uses — while the invalidation the page depends on silently stops matching in the browser.
That is the failure this rule exists for: a green suite that is testing a cache nobody has.

Spread the real module instead, and mock only the request functions. The factory runs above the
file's imports, so everything it reaches for is hoisted with it:

```ts
const mocks = vi.hoisted(() => ({
  workload: { workloadId: 'w1', name: 'web' },
}))

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  getWorkload: vi.fn().mockResolvedValue(mocks.workload),
}))
```

A plain top-level `const workloadFixture` referenced inside the factory throws
`ReferenceError: Cannot access 'workloadFixture' before initialization` — the fixture has to go
through `vi.hoisted` (as `ContainerCard.test.ts` and `SettingsAgentsSection.test.ts` do for their
handles) or be built inside the factory.

`vi.importActual<typeof import('@/api/workloads')>('@/api/workloads')` does the same job where the
factory needs the module under another name. Either way the keys are the ones the page uses.

**Mock the requests. Never the keys.** The same goes for anything else the module derives rather
than states: if the test writes it out by hand, it is asserting against its own copy.

No test file re-declares a key factory any more: the twenty-five that did now spread the real
module, and the mocks whose only content was the copied keys are gone. `ContainerCard.test.ts`,
`WorkloadCard.test.ts`, `Sidebar.test.ts`, `RuntimeDrawer.test.ts` and the page tests above are
models to follow rather than counter-examples. Do not add an exception.

Replacing a module wholesale — `vi.mock(path, () => ({ … }))`, with no spread — is still how the
mocks of `@/api/mutations` and `@/api/client` are written, and that is fine: neither module exports
a key factory, so there is nothing for the mock to shadow. The rule is about what the module
*derives*. A module that exports keys is spread; one that exports only calls may be replaced.

## 2. A page has a line budget

ESLint holds every production `web/src` `.vue` and `.ts` file to the ceiling declared in
`.file-budgets` (400 lines). The pages that already exceeded it are exempt from the rule and held
at their exact length by `scripts/check-file-budgets.sh`, so an exempted page may shrink and never
grow. Shrinking one is not free either: the hook fails until the number is lowered to match, in the
same commit (`scripts/check-file-budgets.sh --update`). See AGENTS.md, "Frontend files have a line
ceiling".

The number is not an aesthetic. A 1,300-line detail page is one where a reviewer cannot see the
whole of any one concern, the test file mounts the entire thing to check one branch, and a section
cannot be reused because it is not a thing. When a page will not fit, that is the design telling
you which of §3's pieces it is hiding.

## 3. Detail pages are composable-first

A detail page owns three things: its route parameters, its layout, and which sections exist.
Everything else is a composable or a section component.

| Concern | Where it goes | Examples in the tree |
| --- | --- | --- |
| A flow shared by more than one page | `web/src/composables/` | `useJobRun`, `useMutateWithFeedback`, `useDeepLinkActions`, `useActionGate`, `useCopyId`, `usePrunePreflight`, `useRuntimeDrawerTarget` |
| A derived read, gate or formatting rule | `web/src/composables/` | `useAgentReachability`, `useNodeHostname`, `useAuditResultLabel` |
| A block of the page with its own markup | `web/src/components/detail/` | `ConfigurationSection`, `ActivitySection`, `ContainerImageSection` — each about a hundred lines. (`InstancesSection` and `ContainerWorkloadDetail` are the same idea at 897 and 566 lines: both are budgeted offenders awaiting their own split, not models.) |
| Route parameters, layout, section order | the page | any `*DetailPage.vue` |

Why composable-first rather than "extract when it gets long":

- **A composable is testable without a page.** `useJobRun`'s toast-and-invalidate behavior is one
  test, not one test per page that triggers a run.
- **A shared flow behaves the same everywhere by construction.** `useJobRun` is used by
  `MaintJobRow`, `MaintenancePage` and `MaintenanceJobDetailPage`; three inline copies would eventually
  disagree about which queries to invalidate, and the one nobody read would be the stale one.
- **The page stays readable as a list of sections**, which is also what makes the budget in §2
  achievable rather than a rule to be exempted from.

Before writing a new composable, search `web/src/composables/` for one that already answers the
question — by behavior, not by the name you were about to give it.

---

## Checklist

- [ ] No query-key factory re-declared in a mock; the real module is spread and only requests are
      mocked
- [ ] Anything the mock factory closes over is `vi.hoisted` or built inside it
- [ ] Page fits the ceiling, or is an existing budgeted file that got no longer
- [ ] Shared flows and derived reads live in composables; page-sized markup blocks live in
      `components/detail/`
- [ ] Searched for an existing composable before adding one
