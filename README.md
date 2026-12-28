# Octoview

A simple, read-only, GitHub-like view of one organization: files, pull requests, and pipelines. A Go server holds a GitHub token, reads the GitHub API, and serves a React single-page app.

**There is no login.** Anyone who can reach the server can read everything the token can read. It listens on `127.0.0.1` by default. To share it, put it behind a VPN or an authenticating proxy.

## Set up

### 1. Create a GitHub token

1. On GitHub, open **Settings** -> **Developer settings** -> **Personal access tokens** -> **Fine-grained tokens** -> **Generate new token**.
2. **Resource owner**: the organization, not your personal account.
3. **Repository access**: **All repositories**.
4. **Repository permissions**, all **Read-only**:

   | Permission | Used for |
   | --- | --- |
   | Actions | Pipelines, jobs, logs |
   | Commit statuses | Pull request checks |
   | Contents | Files, branches, commits |
   | Metadata | Repository list (added by GitHub) |
   | Pull requests | Pull requests, comments, reviews, diffs |

5. Leave everything else at **No access**.

If the organization requires approval, the token stays pending, and sees only public repositories, until an owner approves it. A classic token with the `repo` scope also works, but it allows writes, so prefer a fine-grained one.

### 2. Configure

```
cp .env.example .env
```

Set the token and the organization in `.env`. Variables set in the environment win over the file.

| Variable | Default | Meaning |
| --- | --- | --- |
| `OCTOVIEW_GITHUB_TOKEN` | required | Personal access token |
| `OCTOVIEW_ORG` | required | Organization login |
| `OCTOVIEW_ADDR` | `127.0.0.1:8080` | Listen address |
| `OCTOVIEW_DB` | `./octoview.db` | SQLite file with the repository list |
| `OCTOVIEW_GITHUB_API_URL` | `https://api.github.com` | API address, for tests only |

### 3. Run

With Docker:

```
docker compose up -d --build
```

Or with Go 1.27 and Node.js 24:

```
make build
./bin/octoview serve
```

Then open http://127.0.0.1:8080.

## Repository list

The list of repositories is stored in SQLite. It is read from GitHub the first time the server starts, and after that only when you run `sync`. A new repository is not available until then. The server can keep running.

```
./bin/octoview sync
docker compose exec octoview octoview sync
```

To refresh it every night with cron:

```
0 3 * * * cd /path/to/octoview && ./bin/octoview sync
```

Everything else comes from the GitHub API and is cached in memory for up to a minute.

## Open a GitHub link

Paste a GitHub URL in the box on the main page. Paths are the same as on GitHub, so you can also replace `https://github.com` with the Octoview address.

## Limits

- Pull request checks show GitHub Actions runs and commit statuses. Checks that other apps report only through the Checks API do not appear, because fine-grained tokens cannot read them.
- Job logs appear when the job completes, as GitHub provides them only then.
- Images uploaded to comments in private repositories may not display, because GitHub requires its own login for them.

## Development

```
make dev     # Vite on http://localhost:5173 and the server on :8080
make test    # Go and frontend tests
make lint
make e2e     # browser tests against a fake GitHub, needs Google Chrome
```

`cmd/fakegithub` serves the fake GitHub API that the tests use.
