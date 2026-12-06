# Changelog

What changed in each laman release. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and laman uses
[semantic versioning](https://semver.org/).

Each release's notes on GitHub come from its section here, so add your
change under **Unreleased** as you go. When releasing, rename that heading
to the version and date, then tag.

## [Unreleased]

## [0.2.1] - 2026-12-06

### Added

- Apps page: a **Check for updates** button looks up each app's newest
  version right away instead of waiting for the hourly check.

### Fixed

- An app whose version lookup fails (for example, when GitHub is rate
  limiting) keeps the newest version laman already knew, so its update
  button no longer disappears.

## [0.2.0] - 2026-12-05

### Added

- Laravel for Go and Laravel for Rust apps are found from the project folder
  and served at `https://<name>.test` through their dev servers (`air` for Go,
  `cargo run` for Rust), with `SERVER_PORT` and `SERVER_HOST` set by laman.
- `laman install go` and `laman install rust`. Rust asks before installing
  Microsoft's C++ Build Tools (3 to 6 GB, one admin prompt); `--yes` skips the
  question.
- `laman install laravel` installs the Laravel CLI, and `laman laravel` runs it.
  Run the install again to update it; laman never updates it by itself.
- `laman new <name> --go` and `--rust` start a Laravel for Go or Laravel for
  Rust project on PostgreSQL, also from the dashboard's **New project**.
- Reverb for Go and Rust apps, as a worker. Rust apps need the `reverb` cargo
  feature, which the dashboard can add to `Cargo.toml` after backing it up.
- The dashboard shows Go and Rust sites with their dev server, and the Go,
  Rust and Laravel CLI toolchains.
- `laman new` adds the new site to the hosts file right away, with one admin
  prompt, when laman is running. `--no-hosts` skips that; run `laman hosts`
  later.
- `laman new` takes the Laravel installer's choices: `--kit
  react|vue|svelte|livewire` or `--using vendor/package`, `--auth
  laravel|workos|none`, `--teams`, `--livewire-class-components`, `--tests
  pest|phpunit` and `--boost` / `--no-boost`.

### Changed

- `laman new` makes Laravel projects with the Laravel installer (`laravel new
  --php`), installing it when it is missing. The database is created first;
  if the installer fails, the half-made folder is removed and the database is
  dropped while it is still empty. The starters `laravel-react`, `laravel-vue`
  and `laravel-livewire` still work, as `laravel --kit react|vue|livewire`.

## [0.1.8] - 2026-12-03

### Fixed

- Installing or updating laman no longer fails with "Access denied" when
  another `laman` command (a share, a dev server, `laman php`) is running in
  a terminal. The running copy is moved aside and removed on a later install.
- The site page's Raw `.env` tab shows the new file after **Set up .env** for
  Reverb, instead of the old text that then refused to save.
- Going Back from a site page while a dropdown had focus left the old page on
  screen.
- On narrow windows, the site page's tabs no longer slide over the top bar
  when you scroll.
- The `.env` API refuses sites that have no project folder (proxy sites)
  instead of reading the `.env` in laman's own working folder.

## [0.1.7] - 2026-11-24

### Added

- `.env` editor on the site page: a table with masked secrets, a Raw tab for
  the whole file, keys missing compared with `.env.example`, create from the
  example, generate `APP_KEY`, and dated backups you can restore.
- The site page has tabs: Overview, Environment and Workers, with a mark for
  unsaved changes, a worker badge and a line that points at what needs
  attention.
- PHP trusts laman's local certificate authority, so PHP code can call
  `https://*.test` addresses.
- App updates migrate the app's database from a snapshot and roll back if any
  step fails.
- DBZuper's background workers (transfers and the default queue) run with
  laman and are held stopped while it updates or is removed.
- When a port is busy, laman names the program holding it (WSL, Docker,
  Laragon, IIS).
- The tray pops up a warning when starting, stopping, restarting or switching
  something fails.

## [0.1.6] - 2026-11-20

### Added

- Queue workers and Laravel Reverb per site: switch them on, and laman starts
  them with laman, restarts them if they crash and follows PHP and service
  changes. `laman queue` and `laman reverb` on the command line.
- Reverb is served at `wss://<site>.test/app`, and **Set up .env** writes
  laman's Reverb values into the project's `.env` (with a backup).
- Home shows the running workers and can stop them all.
- Worker logs on the site page; the Queues page says when no worker is
  running.

## [0.1.5] - 2026-11-19

### Added

- A page for each site: a map of what the project uses (PHP, database,
  Redis, mail, queue, Node), read from its `.env`, `wp-config.php` or
  `DATABASE_URL`, plus the framework version and the size of the project.
- Install missing `vendor` or `node_modules` from that page.

### Fixed

- The dashboard fits narrow windows: the top bar no longer widens the page.

## [0.1.4] - 2026-11-15

### Added

- `laman import laragon` and an Import from Laragon screen: brings Laragon's
  project folders and MySQL databases into laman. Laragon's own data is only
  read.
- PHP fit: laman reads each project's PHP requirement from `composer.json`,
  warns when the site's PHP doesn't fit and offers a version that does.

## [0.1.3] - 2026-11-13

### Added

- `laman new` and a New project form: start a Laravel project (plain or with
  the React, Vue or Livewire starter kit), WordPress, plain PHP or Vite, with
  a MariaDB, PostgreSQL or SQLite database.

## [0.1.2] - 2026-11-12

### Added

- Stop, start or restart one server at a time.
- Open a site's folder, or open it in your code editor, from the dashboard.
- A Project folders view, keyboard shortcuts and a more readable light theme.

### Fixed

- The version shown in Windows' Apps & features stays in step after
  `laman update`.
- Stopping laman from the dashboard asks for a second click.

## [0.1.1] - 2026-11-11

### Added

- Node projects use the package manager they declare (`packageManager` or
  their lock file) and a Node version that fits `engines.node`.
- `laman install bun`, plus `laman bun` and `laman bunx`.

### Fixed

- Uninstalling touches only laman's own tray, start-up entry and PATH
  entries.

## [0.1.0] - 2026-11-11

First public release.

### Added

- Folders become `https://<folder>.test` sites, served by an embedded Caddy
  with laman's own local certificate authority.
- PHP (several versions side by side, one per site with `laman isolate`),
  MariaDB, PostgreSQL, Redis, Mailpit and Node, downloaded and
  checksum-verified where the publisher allows.
- Switch and upgrade database versions, keeping the old data for rollback.
- PHP extensions and Xdebug, one command each.
- Node dev servers behind their own `.test` name.
- `laman share` for a public link through a Cloudflare tunnel, or your own
  domain.
- Apps: Adminer, phpMyAdmin, phpRedisAdmin and DBZuper at their own `.test`
  address.
- Queues page with failed jobs, retry and delete.
- Web dashboard, tray icon, setup program, and updates from the dashboard or
  `laman update`.

[Unreleased]: https://github.com/raditzfarhan/laman/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/raditzfarhan/laman/compare/v0.1.8...v0.2.0
[0.1.8]: https://github.com/raditzfarhan/laman/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/raditzfarhan/laman/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/raditzfarhan/laman/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/raditzfarhan/laman/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/raditzfarhan/laman/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/raditzfarhan/laman/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/raditzfarhan/laman/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/raditzfarhan/laman/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/raditzfarhan/laman/releases/tag/v0.1.0
