import { memo } from "react";
import { KeyRound, Lock, ShieldCheck } from "lucide-react";
import loginHeroUrl from "@/assets/login-hero.jpg";
import type { Institution } from "@/lib/institutions";
import { cn } from "@/lib/utils";
import { PLATFORM_NAME, getBrandName } from "./auth-constants";
import { InstitutionAvatar } from "./institution-avatar";

/** Minimalist architectural arch crest for the platform identity. */
function PlatformCrest({ className = "h-10 w-10" }: { className?: string }) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        className,
        "flex shrink-0 items-center justify-center rounded-xl border border-white/20 bg-white/[0.08] text-[#EDE3CE] shadow-[inset_0_1px_0_rgba(255,255,255,0.22),0_6px_18px_-6px_rgba(0,0,0,0.45)] backdrop-blur-md",
      )}
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        className="h-[56%] w-[56%]"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M5 20V11a7 7 0 0 1 14 0v9" />
        <path d="M9 20v-7a3 3 0 0 1 6 0v7" />
        <path d="M3.5 20h17" />
        <circle cx="12" cy="7.5" r="0.75" fill="currentColor" stroke="none" />
      </svg>
    </div>
  );
}

/** What the showcase says of the institution being signed in to. */
function InstitutionIdentity({ institution }: { institution: Institution }) {
  return (
    <div className="animate-in fade-in slide-in-from-bottom-2 duration-500">
      <p className="flex items-center gap-2.5 text-[11px] font-semibold uppercase tracking-[0.22em] text-[#EDE3CE]/80">
        <span aria-hidden="true" className="h-px w-6 bg-[#C9AD74]/80" />
        Signing in to
      </p>
      <h2 className="login-font-serif mt-3.5 text-[2.35rem] xl:text-[2.85rem] font-normal leading-[1.06] tracking-[-0.02em] text-white text-balance drop-shadow-sm">
        {institution.name}
      </h2>
      {institution.motto && (
        <p className="login-font-serif mt-4 max-w-md text-[1.05rem] italic leading-relaxed text-[#EDE3CE]/85 text-pretty">
          “{institution.motto}”
        </p>
      )}

      <dl className="mt-7 grid max-w-lg grid-cols-2 gap-x-6 gap-y-4 rounded-2xl border border-white/[0.13] bg-[#071020]/55 p-4 backdrop-blur-md">
        <div>
          <dt className="text-[10px] font-semibold uppercase tracking-[0.18em] text-white/55">
            Campus
          </dt>
          <dd className="mt-1 text-[13px] font-medium text-white/95">
            {institution.campus}, {institution.city}
          </dd>
        </div>
        <div>
          <dt className="text-[10px] font-semibold uppercase tracking-[0.18em] text-white/55">
            Established
          </dt>
          <dd className="login-font-mono mt-1 text-[13px] font-medium text-white/95">
            {institution.established}
          </dd>
        </div>
        <div className="col-span-2 flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.1] pt-3">
          <div>
            <dt className="sr-only">Verified domain</dt>
            <dd className="login-font-mono inline-flex items-center gap-1.5 rounded-lg border border-white/[0.12] bg-white/[0.06] px-2.5 py-1 text-[11px] text-white/90">
              <ShieldCheck className="h-3.5 w-3.5 text-[#C9AD74]" />
              {institution.domain}
            </dd>
          </div>
          <span className="text-[11px] font-medium text-white/60">
            {institution.type}
          </span>
        </div>
      </dl>
    </div>
  );
}

/** The calm platform identity shown until an institution is chosen. */
function PlatformIdentity() {
  return (
    <div className="animate-in fade-in slide-in-from-bottom-2 duration-500">
      <p className="flex items-center gap-2.5 text-[11px] font-semibold uppercase tracking-[0.22em] text-[#EDE3CE]/80">
        <span aria-hidden="true" className="h-px w-6 bg-[#C9AD74]/80" />
        Institutional sign-in
      </p>
      <h2 className="login-font-serif mt-3.5 text-[2.5rem] xl:text-[3.05rem] font-normal leading-[1.06] tracking-[-0.022em] text-white text-balance drop-shadow-sm">
        One quiet doorway{" "}
        <span className="italic text-[#EDE3CE]">to every campus.</span>
      </h2>
      <p className="mt-4 max-w-md text-[13.5px] leading-relaxed text-white/75 text-pretty">
        Find your institution, then sign in with the account it issued you:
        attendance, timetables, results and records, unified with quiet clarity.
      </p>

      <div className="mt-7 grid max-w-lg grid-cols-1 gap-2.5 sm:grid-cols-2">
        <div className="flex items-start gap-2.5 rounded-2xl border border-white/[0.11] bg-[#071020]/48 p-3.5 backdrop-blur-md">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-[#C9AD74]" />
          <p className="text-[11.5px] leading-snug text-white/80">
            Strictly scoped to your institution; sign-in never crosses tenants.
          </p>
        </div>
        <div className="flex items-start gap-2.5 rounded-2xl border border-white/[0.11] bg-[#071020]/48 p-3.5 backdrop-blur-md">
          <KeyRound className="mt-0.5 h-4 w-4 shrink-0 text-[#C9AD74]" />
          <p className="text-[11.5px] leading-snug text-white/80">
            Credentials are issued and reset by your campus administrators.
          </p>
        </div>
      </div>
    </div>
  );
}

/** Left-column desktop branding. Memoized so form typing never re-renders it. */
export const LoginShowcase = memo(function LoginShowcase({
  institution,
}: {
  institution?: Institution;
}) {
  return (
    <aside className="hidden shrink-0 lg:sticky lg:top-0 lg:flex lg:h-screen lg:w-[46%] xl:w-[48%] lg:p-4 xl:p-5">
      <div className="relative flex w-full flex-col justify-between overflow-hidden rounded-[28px] bg-[#0A1324] p-9 xl:p-11 text-white shadow-[0_32px_80px_-28px_rgba(8,15,32,0.52)] ring-1 ring-slate-900/15 dark:ring-white/10">
        {/* Bespoke twilight architectural backdrop */}
        <img
          src={loginHeroUrl}
          alt=""
          aria-hidden="true"
          className="login-hero-media pointer-events-none absolute inset-0 h-full w-full select-none object-cover object-center"
        />

        {/* Subtle tint wash harmonizing with the selected institution */}
        {institution && (
          <div
            aria-hidden="true"
            className={cn(
              "pointer-events-none absolute inset-0 bg-gradient-to-br opacity-20 mix-blend-soft-light transition-opacity duration-500",
              institution.gradient,
            )}
          />
        )}

        {/* Multi-layered editorial contrast scrims: keep upper arches luminous, anchor bottom text cleanly */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-0"
        >
          <div className="absolute inset-0 bg-gradient-to-b from-[#060D1A]/75 via-transparent via-35% to-[#060C18]/95" />
          <div className="absolute inset-0 bg-gradient-to-t from-[#050B16]/94 via-[#091224]/68 via-44% to-transparent" />
          <div className="absolute inset-0 bg-gradient-to-r from-[#060D1A]/45 via-transparent to-transparent" />
        </div>

        {/* Fine architectural inner hairline frame */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-4 rounded-[20px] border border-white/[0.11]"
        />

        <header className="relative z-10 flex items-center justify-between gap-4 px-1 pt-1">
          <div className="flex min-w-0 items-center gap-3">
            {institution ? (
              <InstitutionAvatar institution={institution} size="md" />
            ) : (
              <PlatformCrest className="h-11 w-11" />
            )}
            <div className="min-w-0">
              <p className="truncate text-[13.5px] font-semibold tracking-[0.015em] text-white">
                {institution?.shortName ?? PLATFORM_NAME}
              </p>
              <p className="text-[11px] text-white/65">
                {institution
                  ? `${PLATFORM_NAME} portal`
                  : "Institution management"}
              </p>
            </div>
          </div>

          <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-white/[0.14] bg-[#071020]/50 px-3 py-1 text-[10px] font-semibold uppercase tracking-[0.14em] text-white/80 backdrop-blur-md">
            <span
              aria-hidden="true"
              className={cn(
                "h-1.5 w-1.5 rounded-full",
                institution ? "bg-emerald-400" : "bg-[#C9AD74]",
              )}
            />
            {institution ? (
              <span className="login-font-mono">{institution.code}</span>
            ) : (
              "Verified Access"
            )}
          </span>
        </header>

        <div className="relative z-10 mt-auto px-1 pb-6 pt-24">
          {institution ? (
            // Keyed, so switching institutions replays the entrance
            <InstitutionIdentity
              key={institution.id}
              institution={institution}
            />
          ) : (
            <PlatformIdentity />
          )}
        </div>

        <footer className="relative z-10 flex items-center justify-between border-t border-white/[0.11] px-1 pt-4 text-[11px] text-white/55">
          <span>
            © {new Date().getFullYear()} {PLATFORM_NAME}
          </span>
          <span className="flex items-center gap-1.5">
            <Lock className="h-3 w-3 text-[#C9AD74]/85" />
            Institution-scoped sign-in
          </span>
        </footer>
      </div>
    </aside>
  );
});

/** Compact architectural brand banner shown above the form on screens without the showcase column. */
export const MobileBrand = memo(function MobileBrand({
  institution,
}: {
  institution?: Institution;
}) {
  return (
    <div className="relative mb-7 flex items-center gap-3 overflow-hidden rounded-2xl bg-[#0A1324] px-4 py-3.5 text-white shadow-[0_14px_34px_-14px_rgba(10,19,36,0.45)] ring-1 ring-slate-900/10 lg:hidden dark:ring-white/10">
      <img
        src={loginHeroUrl}
        alt=""
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 h-full w-full select-none object-cover object-right opacity-55"
      />
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 bg-gradient-to-r from-[#081020]/96 via-[#0A1324]/82 to-[#0A1324]/45"
      />
      <div className="relative z-10">
        {institution ? (
          <InstitutionAvatar institution={institution} size="sm" />
        ) : (
          <PlatformCrest className="h-9 w-9" />
        )}
      </div>
      <div className="relative z-10 min-w-0 flex-1">
        <p className="truncate text-sm font-semibold tracking-wide text-white">
          {getBrandName(institution)}
        </p>
        <p className="truncate text-[11px] text-white/70">
          {institution
            ? `${institution.campus}, ${institution.city}`
            : "Institution management"}
        </p>
      </div>
      <span
        aria-hidden="true"
        className="relative z-10 h-1.5 w-1.5 shrink-0 rounded-full bg-[#C9AD74]"
      />
    </div>
  );
});
