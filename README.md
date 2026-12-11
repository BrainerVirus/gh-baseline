# gh-baseline

Keep your GitHub repository settings on a declared baseline: every repository
you own today and the ones you create tomorrow, across more than one account.

```bash
gh extension install BrainerVirus/gh-baseline
gh baseline init      # writes a starter policy for your account
gh baseline plan      # shows what would change
gh baseline apply     # changes only that, then reads it back
```

Each profile in the policy acts as one GitHub account and may only touch its
owners' repositories, so a work account and a personal one never cross.

**Status:** in development; nothing is released yet. The design and the
slices are in [docs/plan.md](docs/plan.md).

## License

[MIT](LICENSE)
