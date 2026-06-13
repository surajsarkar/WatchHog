# Security Policy

## Supported Versions

Currently, only the latest release of Watchtower receives security updates. We highly recommend always running the latest available version.

| Version | Supported          |
| ------- | ------------------ |
| > 1.0.x | :white_check_mark: |
| < 1.0.0 | :x:                |

## Reporting a Vulnerability

Security is a priority. If you discover a security vulnerability within Watchtower, please do not disclose it publicly or open a public issue.

Instead, please report it via the [GitHub Security Advisory "Report a Vulnerability" feature](https://github.com/surajsarkar/watchtower/security/advisories/new) if enabled, or email the maintainers directly.

### What to Include in Your Report
To help us resolve the issue quickly, please provide the following details:
- **Description:** A brief summary of the vulnerability.
- **Steps to Reproduce:** Exact steps to reproduce the vulnerability, including any configuration files or payloads.
- **Environment:** The OS, Architecture, and Watchtower version you are using.
- **Impact:** What could an attacker achieve by exploiting this vulnerability?

### Our Response Process
1. We will acknowledge receipt of your vulnerability report within 48 hours.
2. We will investigate the issue and determine its impact.
3. If confirmed, we will provide a timeline for the fix.
4. Once the patch is available, we will notify you before public disclosure.
5. If you prefer, we will credit you in the release notes for responsibly disclosing the vulnerability.

## Known Security Boundaries

Watchtower is designed as a local monitoring tool. 
- **API Server:** The local API (`127.0.0.1:9099`) does **not** employ authentication out-of-the-box, as it binds exclusively to the loopback interface (`localhost`). It is designed to be interacted with only by the local TUI (`wtop`).
- **File Permissions:** Watchtower's history logs and config (`~/.watchtower/`) may contain sensitive deployment footprints. Ensure this directory remains properly permissioned (`0700` or `0600` for files) if deployed in a multi-tenant system.

We appreciate your help in keeping Watchtower secure!
