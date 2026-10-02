---
name: vue-page-patterns
description: >
  Frontend page and test patterns for runhold. In vi.mock, spread the real @/api/*
  module and mock only request functions; never re-declare query-key factories.
  Keep production .vue/.ts files under the .file-budgets line ceiling, and split
  detail pages composable-first into web/src/composables/ and
  web/src/components/detail/. Use when writing or editing any web/**/*.test.ts that
  mocks an @/api/* module, or anything under web/src/pages/ or
  web/src/components/detail/. Vitest and Vue Test Utils technique lives in
  vue-testing-best-practices.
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
// Don't. Nothing keeps these literals matching the real factory.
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

Anything the factory closes over goes through `vi.hoisted` (as `ContainerCard.test.ts` and
`SettingsAgentsSection.test.ts` do for their handles) or is built inside the factory.

`vi.importActual<typeof import('@/api/workloads')>('@/api/workloads')` does the same job where the
factory needs the module under another name. Either way the keys are the ones the page uses.

**Mock the requests. Never the keys.** The same goes for anything else the module derives rather
than states: if the test writes it out by hand, it is asserting against its own copy.

Models: `ContainerCard.test.ts`, `WorkloadCard.test.ts`, `Sidebar.test.ts`,
`RuntimePanel.test.ts`. Do not add an exception.

Replacing a module wholesale — `vi.mock(path, () => ({ … }))`, with no spread — is still how the
mocks of `@/api/mutations` and `@/api/client` are written, and that is fine: neither module exports
a key factory, so there is nothing for the mock to shadow. The rule is about what the module
*derives*. A module that exports keys is spread; one that exports only calls may be replaced.

## 2. A page has a line budget

ESLint holds every production `web/src` `.vue` and `.ts` file to the `# ceiling` value in
`.file-budgets`. The pages that already exceeded it are exempt from the rule and held
at their exact length by `scripts/check-file-budgets.sh`, so an exempted page may shrink and never
grow. Shrinking one is not free either: the hook fails until the number is lowered to match, in the
same commit (`scripts/check-file-budgets.sh --update`). See AGENTS.md, "Frontend files have a line
ceiling".

When a page will not fit, that is the design telling you which of §3's pieces it is hiding.

## 3. Detail pages are composable-first

A detail page owns three things: its route parameters, its layout, and which sections exist.
Everything else is a composable or a section component.

| Concern | Where it goes | Examples in the tree |
| --- | --- | --- |
| A flow shared by more than one page | `web/src/composables/` | `useJobRun`, `useMutateWithFeedback`, `useDeepLinkActions`, `useActionGate`, `useCopyId`, `usePrunePreflight`, `useRuntimePanel` |
| A derived read, gate or formatting rule | `web/src/composables/` | `useAgentReachability`, `useNodeHostname`, `useAuditResultLabel` |
| A block of the page with its own markup | `web/src/components/detail/` | `ConfigurationSection`, `ActivitySection`, `ContainerImageSection`. A section listed in `.file-budgets` is an offender awaiting its own split, not a model. |
| Route parameters, layout, section order | the page | any `*DetailPage.vue` |

Why composable-first rather than "extract when it gets long":

- **A composable is testable without a page, and a shared flow behaves the same everywhere by
  construction.** `useJobRun`'s toast-and-invalidate behavior is one test, and its callers cannot
  drift apart on which queries to invalidate.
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
- [ ] `make verify-web` and `scripts/check-file-budgets.sh` clean (`--update` after shrinking a
      budgeted file); fix and re-run until both are
