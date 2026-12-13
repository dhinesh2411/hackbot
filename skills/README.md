# Skills catalog

Hackbot does not bake the full skill catalog into the Go binary. It mounts and
imports skills from the host:

```text
~/.agents/skills              -> /skills (container, read-only)
~/.config/opencode/skills     -> /home/hackbot/.config/opencode/skills
```

The GitHub release for this version publishes the catalog as a separate asset so
the source repository stays small:

```text
hackbot-skills-v2.3.13.tar.gz
```

Install it with:

```bash
./scripts/install-skills.sh v2.3.13
```

The archive contains:

- `agents-skills/` — the main catalog, extracted to `~/.agents/skills`
- `config-skills/` — local opencode skills, extracted to `~/.config/opencode/skills`

## BEH-65 skills

The public archive includes redacted versions of:

- `beh-65-findings` — full 65-finding playbook
- `beh-65-retest` — compact retest index used by the `BEH-65 Retester` agent

Lab credentials, tokens, passwords and hostnames are replaced with placeholders
in the public archive. The unredacted local copy remains on the machine that
generated it; do not publish it.

## Import into Hackbot

After extracting, import a skill directory through the API:

```bash
curl -X POST http://127.0.0.1:8080/api/skills/import \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"dir":"/skills/beh-65-retest"}'
```

Or use the UI: **Skills → Import**.
