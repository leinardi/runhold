<!-- markdownlint-disable MD041 -->
<!--
Any HTML comment will be stripped when the markdown is rendered, so you don't need to delete them.
-->

## Summary

<!-- Short description of what this PR does. -->

## Pull request checklist

- [ ] I am targeting the `main` branch
- [ ] I have **rebased** this branch on top of the destination branch
- [ ] I have executed `make check` locally *before creating the commit* and it has run successfully
- [ ] Every commit message follows [Conventional
      Commits](https://www.conventionalcommits.org/en/v1.0.0/) with a scope
      (`type(scope): subject`), and its type matches whether the change ships (`feat`/`fix` for what
      users should receive, see AGENTS.md)
- [ ] I have performed a self-review of my own code
- [ ] There are no `WIP` commits in this PR
- [ ] **IaC safety:** no declared deployment intent is modified (service specs, image references,
  env vars, mounts, labels, networks, secrets, configs untouched)
- [ ] New/changed mutating actions produce an audit event and require admin RBAC
- [ ] I ran the validation commands for every area touched (see the Validation section of AGENTS.md)

## Type of changes

<!-- Tick all that apply: -->

- [ ] 🐛 Bug fix
- [ ] ✨ New feature
- [ ] 🔧 Refactoring
- [ ] 📜 Docs
- [ ] 🧰 CI / tooling / infra
- [ ] Other (describe in Summary)
