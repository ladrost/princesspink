// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
)

// SeededPageSummary summarizes one page ensured during [Bootstrap].
type SeededPageSummary struct {
	// Slug is the canonical page slug.
	Slug string

	// PageType classifies the seeded page.
	PageType domain.PageType

	// AccessScope records PUBLIC vs. AUTHENTICATED_RBAC.
	AccessScope domain.PageAccessScope

	// ContentSHA384 records the deterministic SHA-384 digest of revision 1.
	ContentSHA384 string

	// Created reports whether this run inserted revision 1 (false when already seeded).
	Created bool
}

// BootstrapReport summarizes an idempotent `website-service bootstrap` run.
type BootstrapReport struct {
	// Pages lists all seeded system and initial methodology pages.
	Pages []SeededPageSummary
}

type defaultSeedSpec struct {
	slug                   string
	pageType               domain.PageType
	title                  string
	metaDescription        string
	contentMarkdown        string
	changeSummary          string
	allowedRoles           []domain.Role
	requiresOperatorReview bool
}

func defaultSeedSpecs() []defaultSeedSpec {
	return []defaultSeedSpec{
		{
			slug:                   "landing",
			pageType:               domain.PageTypeLandingPage,
			title:                  "PrincessPink — Scientific Human Reproduction & Lineage RPG",
			metaDescription:        "Open-source scientific population-level simulation of human reproduction and generational lineage presented through a pen-and-paper RPG interface.",
			changeSummary:          "Idempotent first-run bootstrap seed for Landing Page (/)",
			requiresOperatorReview: true,
			contentMarkdown: `# PrincessPink

**An open-source, scientific, population-level simulation of human reproduction and generational lineage presented through a pen-and-paper RPG interface.**

## Scientific Purpose & Natural Lifecycles

PrincessPink models 23-pair diploid inheritance, Hardy-Weinberg founder synthesis, ovarian follicular reserves, spermatogenesis cohorts, endocrine readiness, gestational dynamics, and natural actuarial mortality through deterministic seeded stochastic simulation and versioned peer-reviewed reference curves.

- **Natural Biological Lifecycles:** Characters progress strictly through peaceful, natural demographic and biological lifecycles.
- **Clinical & Tabletop Modeling:** Reproductive biology is represented solely through abstract scientific parameters, clinical indicators, and pen-and-paper statistical checks.

## Access & Account Registration

All interactive character sheets, multi-generational family trees, world and campaign chats, and the Scientific Research Observatory reside strictly behind authentication.

- [Sign In](/auth/sign-in) to access your Player, Game Master, Scientist, or Administrator workspace.
- [Create an Account](/auth/sign-up) as a **Player** or **Biology Scientist**.
- [Reset Password](/auth/password-reset) if you need to recover account access.

## Legal & Data Protection Notices

Please review our statutory operator disclosures and European GDPR privacy documentation before registering:

- [Imprint](/imprint)
- [Privacy Policy](/privacy)
`,
		},
		{
			slug:                   "imprint",
			pageType:               domain.PageTypeImprint,
			title:                  "Imprint & Statutory Operator Information",
			metaDescription:        "Mandatory operator identification, Data Controller contact details, DPO notice, and EU GDPR Art. 13/14 transparency baseline for PrincessPink.",
			changeSummary:          "Idempotent first-run bootstrap seed for Imprint (/imprint)",
			requiresOperatorReview: true,
			contentMarkdown: `# Imprint

> **Operator Pre-Launch Review Required:** Replace the controller and legal entity placeholders below via the authenticated System Administrator Website Portal before opening public traffic.

## Service Operator & Data Controller (EU GDPR Art. 13 / Art. 14)

- **Operator / Legal Entity:** [Operator Legal Name Placeholder]
- **Registered Postal Address:** [Street Address, Postal Code, City, Country Placeholder]
- **Controller Contact Email:** [legal-controller@example.invalid]
- **Data Protection Officer (DPO):** [dpo@example.invalid]
- **Project License:** BSD 3-Clause Open-Source License

## Lawful Basis, Retention & Cookie Transparency Summary

- **Lawful Bases (GDPR Art. 6):** Account administration and role-play participation operate under Art. 6(1)(b) (contractual performance); statutory security/abuse auditability under Art. 6(1)(c) and Art. 6(1)(f); and optional non-essential preferences strictly under unbundled opt-in Art. 6(1)(a) consents (default disabled).
- **Retention Limits (GDPR Art. 5(1)(e)):** Authentication sessions expire cleanly, portable data exports auto-purge after **72 hours**, and scheduled Art. 17 account erasures shred per-user PII encryption keys irreversibly after the statutory grace period.
- **Strictly Necessary Cookies Only:** PrincessPink issues strictly necessary security cookies only (zero advertising, behavioral tracking, or third-party analytics cookies).

For complete privacy disclosures and your Chapter III rights, read the [Privacy Policy](/privacy).
`,
		},
		{
			slug:                   "privacy",
			pageType:               domain.PageTypePrivacyPolicy,
			title:                  "Privacy Policy (EU GDPR)",
			metaDescription:        "European GDPR Art. 13/14 transparency notice, unbundled Art. 7 consent rules, quantum-safe crypto-shredding, EU/EEA residency, and Data-Subject Rights.",
			changeSummary:          "Idempotent first-run bootstrap seed for Privacy Policy (/privacy)",
			requiresOperatorReview: true,
			contentMarkdown: `# Privacy Policy (Regulation (EU) 2016/679 — GDPR)

> **Operator Pre-Launch Review Required:** Customize Data Controller identity and DPO contact placeholders via the authenticated System Administrator Website Portal before production cutover. Any published revision updates the SHA-384 policy fingerprint pinned by account consent records.

## 1. Data Controller & EU/EEA Processing Residency

- **Data Controller:** [Operator Legal Name Placeholder] ([privacy-controller@example.invalid])
- **Data Protection Officer (DPO):** [dpo@example.invalid]
- **Primary Cloud Residency:** European Union / EEA Azure regions (for example, germanywestcentral, westeurope, and swedencentral).

## 2. Data Minimization, Pseudonymity & Fictional Biology Separation

- **Minimal Account Data:** PrincessPink processes only your email address (encrypted via per-user quantum-safe keys and keyed 48-byte HMAC-SHA-384 blind indexes), display name, salted Argon2id password verifier, role/MFA state, and security session metadata.
- **Age Threshold Without Birthdates (GDPR Art. 8):** Sign-up verifies statutory minimum age strictly via a boolean threshold attestation; real-world birthdates are never collected or stored.
- **Zero-PII Audit Logs & Fictional Biology:** Audit records store non-PII UUIDv7 references only. Simulated character genetics, health, and reproductive attributes represent purely fictional synthetic simulations—never real-world Special Category Data under Art. 9.
- **No Art. 22 Automated Legal Decisions:** No automated profiling produces legal or similarly significant effects on users.

## 3. Lawful Bases & Unbundled Optional Consents (Art. 6 & Art. 7)

1. **Contractual Necessity — Art. 6(1)(b):** Account authentication, group participation, character ownership/transfers, and privacy self-service.
2. **Legal Compliance & Security — Art. 6(1)(c) / Art. 6(1)(f):** Bounded session security metadata, abuse prevention, and statutory GDPR Data-Subject Request logs.
3. **Unbundled Optional Consents — Art. 6(1)(a):** Optional community display attribution and optional product communications default strictly to **disabled** at sign-up and may be granted or withdrawn at any time after login under **Account Privacy**.

## 4. Strictly Necessary Security Cookies Only

PrincessPink uses strictly necessary HTTP cookies (` + "`HttpOnly; Secure; SameSite=Strict`" + `) solely for authenticated session continuity and CSRF protection. No third-party tracking, advertising, or analytics cookies are used.

## 5. Quantum-Safe Encryption & Per-User Crypto-Shredding

All personal user fields are encrypted with post-quantum hybrid **ML-KEM-1024 + P-384** wrapped per-user Data Encryption Keys alongside **Double Customer-Managed Keys** at rest and **Post-Quantum Hybrid TLS 1.3** in transit.

## 6. Storage Limitation & Data-Subject Rights (Art. 15–21 & Art. 77)

Once signed in, visit **Account Privacy** to exercise your rights:

- **Access & Portability (Art. 15 & Art. 20):** Download a machine-readable JSON archive (` + "`72-hour`" + ` availability TTL before automatic purge).
- **Rectification (Art. 16):** Update your email address or request governance metadata review.
- **Erasure (Art. 17):** Schedule permanent cryptographic erasure of your personal encryption key (detaching remaining fictional characters so shared community lineages remain intact without exposing your identity).
- **Restriction & Objection (Art. 18 & Art. 21):** Restrict processing or object to legitimate-interest metadata processing.
- **Supervisory Authority (Art. 77):** You retain the right to lodge a complaint with a competent EU supervisory authority.

See [Imprint](/imprint) for statutory operator details or [Sign In](/auth/sign-in) to manage your privacy settings.
`,
		},
		{
			slug:                   "methodology",
			pageType:               domain.PageTypeCustomStatic,
			title:                  "Scientific Simulation Methodology & Statistical Disclosure Overview",
			metaDescription:        "Authenticated overview of PrincessPink biological models, signed read-only SQLite reference datasets, deterministic PRNGs, and k-anonymity protections.",
			changeSummary:          "Idempotent first-run bootstrap seed for authenticated /pages/methodology overview",
			requiresOperatorReview: false,
			allowedRoles: []domain.Role{
				domain.RoleGameMaster,
				domain.RolePlayer,
				domain.RoleScientist,
				domain.RoleSystemAdmin,
			},
			contentMarkdown: `# Scientific Simulation Methodology Overview

Welcome to the authenticated methodological reference for **PrincessPink**.

## 1. Mechanistic Foundations & Zero Hardcoded Magic Constants

All quantitative biological curves, Mendelian allele frequencies, endocrine recovery horizons, gestational risks, and actuarial mortality tables reside strictly inside **versioned, read-only SQLite reference datasets** signed with **SHA-384** digests and **FIPS 204 ML-DSA-65** digital signatures:

- ` + "`genetics_reference.sqlite`" + ` — 23-pair diploid inheritance, Hardy-Weinberg ABO/RhD priors, and receptor-ligand gamete surface parameters.
- ` + "`reproduction_cycle_curves.sqlite`" + ` — Menarche, bi-exponential follicular atresia, ovarian cycling, male lifespan fertility, and consecutive-ejaculation kinetics.
- ` + "`desire_reference_curves.sqlite`" + ` — Gender- and age-specific Desire Point recovery velocities and refractory dynamics.
- ` + "`mammary_reference_curves.sqlite`" + ` — Lifespan fibroglandular contours, gestational mammogenesis/mastalgia curves, and competing-risk breast-neoplasm hazards.
- ` + "`obstetrics_prenatal_curves.sqlite`" + ` — Gestational duration, stage-stratified natural prenatal loss, and RhD alloimmunization tiers.
- ` + "`health_mortality_curves.sqlite`" + ` — Cole LMS anthropometric curves, resting morning heart rate, and abridged actuarial mortality tables.
- ` + "`roleplay_modifier_curves.sqlite`" + ` — Tabletop perturbation modifiers and AD&D check difficulty parameters.

## 2. Reproducibility & Replay Immutability

Every stochastic simulation step uses an explicit seeded ` + "`ChaCha8`" + ` PRNG derived from ` + "`(group_id, sim_tick, event_id)`" + ` (or standalone run identifiers) and records the producing ` + "`service_version`" + ` and ` + "`dataset_semantic_version`" + `. Completed character histories enter ` + "`REPLAY_IMMUTABLE`" + ` mode to preserve canonical scientific consistency across reappearances.

## 3. De-Identification & Statistical Disclosure Control

Aggregated biological analytics enforce strict de-identification (keyed non-reversible subject hashes) and mandatory **k-anonymity small-cell suppression (` + "`k >= 10`" + `)** across all observatory tables and aggregate exports.

## 4. Biology Scientist Guide & Research Change Requests

For full mathematical equations, estimator definitions (Kaplan-Meier, Hardy-Weinberg chi-squared, Wright's F_IS, Wilson 95% confidence intervals), and the literature-cited model calibration proposal workflow, consult **Biology Scientist Guide** (` + "`docs/BIOLOGY_SCIENTIST_GUIDE.md`" + `) and the authenticated Scientist Observatory at [Research Guide](/science/guide) and [Research Change Requests](/science/change-requests).
`,
		},
	}
}

// Bootstrap idempotently seeds the three protected public system pages
// (landing, imprint, privacy) and the initial authenticated /pages/methodology
// scientific overview without ever overwriting operator-edited pages or
// revisions (ADR-0013, ADR-0017, ADR-0025).
func Bootstrap(
	ctx context.Context,
	store PageStore,
	compiler *domain.MarkdownCompiler,
	serviceVersion string,
	logger *slog.Logger,
) (BootstrapReport, error) {
	if store == nil {
		return BootstrapReport{}, fmt.Errorf("%w: page store is nil", domain.ErrInvalidArgument)
	}
	if compiler == nil {
		compiler = domain.NewMarkdownCompiler()
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if serviceVersion == "" {
		serviceVersion = "0.1.0"
	}

	specs := defaultSeedSpecs()
	summaries := make([]SeededPageSummary, 0, len(specs))

	for _, spec := range specs {
		slug, err := domain.ValidateSlug(spec.pageType, spec.slug)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("validate seed slug %q: %w", spec.slug, err)
		}
		title, err := domain.ValidateTitle(spec.title)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("validate seed title %q: %w", spec.slug, err)
		}
		metaDesc, err := domain.ValidateMetaDescription(spec.metaDescription)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("validate seed meta_description %q: %w", spec.slug, err)
		}
		changeSum, err := domain.ValidateChangeSummary(spec.changeSummary)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("validate seed change_summary %q: %w", spec.slug, err)
		}
		roles, err := domain.ValidateAllowedRoles(spec.pageType, spec.allowedRoles, spec.pageType == domain.PageTypeCustomStatic)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("validate seed roles %q: %w", spec.slug, err)
		}
		if scErr := domain.ValidateShowcaseConfig(spec.pageType.AccessScope(), nil); scErr != nil {
			return BootstrapReport{}, scErr
		}

		compiled, err := compiler.Compile(spec.contentMarkdown)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("compile seed markdown %q: %w", spec.slug, err)
		}
		contentSHA := domain.ComputeContentSHA384(title, metaDesc, compiled.NormalizedMarkdown, compiled.RenderedHTML, []byte(`{}`))

		created, err := store.SeedBootstrapPage(ctx, repository.BootstrapPageSeed{
			Slug:                   slug,
			PageType:               spec.pageType,
			Locale:                 "en",
			Title:                  title,
			MetaDescription:        metaDesc,
			ContentMarkdown:        compiled.NormalizedMarkdown,
			RenderedHTML:           compiled.RenderedHTML,
			ContentSHA384:          contentSHA,
			ShowcaseConfig:         nil,
			RequiresOperatorReview: spec.requiresOperatorReview,
			ChangeSummary:          changeSum,
			AllowedRoles:           roles,
			ServiceVersion:         serviceVersion,
		})
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("seed page %q: %w", slug, err)
		}

		logger.InfoContext(ctx, "ensured bootstrap website page",
			slog.String("slug", slug),
			slog.String("page_type", spec.pageType.String()),
			slog.String("access_scope", spec.pageType.AccessScope().String()),
			slog.String("content_sha384", contentSHA),
			slog.Bool("created", created),
		)

		summaries = append(summaries, SeededPageSummary{
			Slug:          slug,
			PageType:      spec.pageType,
			AccessScope:   spec.pageType.AccessScope(),
			ContentSHA384: contentSHA,
			Created:       created,
		})
	}

	return BootstrapReport{Pages: summaries}, nil
}
