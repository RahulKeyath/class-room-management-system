import { memo } from "react";
import { KeyRound, Lock, School, ShieldCheck } from "lucide-react";
import type { Institution } from "@/lib/institutions";
import { PLATFORM_NAME, getBrandName } from "./auth-constants";
import { InstitutionAvatar } from "./institution-avatar";

function PlatformCrest({ className = "h-10 w-10" }: { className?: string }) {
  return (
    <div
      aria-hidden="true"
      className={`${className} flex shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-primary-glow to-sidebar-primary text-white shadow-sm ring-1 ring-inset ring-white/15`}
    >
      <School className="h-1/2 w-1/2" />
    </div>
  );
}

/** What the showcase says of the institution being signed in to. */
function InstitutionIdentity({ institution }: { institution: Institution }) {
  return (
    <div className="animate-in fade-in slide-in-from-bottom-1 duration-500">
      <p className="text-[11px] font-medium uppercase tracking-[0.22em] text-sidebar-foreground/55">
        Signing in to
      </p>
      <h2 className="mt-4 font-serif text-4xl xl:text-[2.75rem] leading-[1.1] tracking-tight text-white text-balance">
        {institution.name}
      </h2>
      {institution.motto && (
        <p className="mt-5 max-w-md font-serif text-base italic leading-relaxed text-sidebar-foreground/75 text-pretty">
          {institution.motto}
        </p>
      )}

      <dl className="mt-10 grid max-w-md grid-cols-2 gap-x-8 gap-y-5 border-t border-white/10 pt-6 text-sm">
        <div>
          <dt className="text-[11px] uppercase tracking-[0.16em] text-sidebar-foreground/50">
            Campus
          </dt>
          <dd className="mt-1 text-white/90">
            {institution.campus}, {institution.city}
          </dd>
        </div>
        <div>
          <dt className="text-[11px] uppercase tracking-[0.16em] text-sidebar-foreground/50">
            Established
          </dt>
          <dd className="mt-1 text-white/90">{institution.established}</dd>
        </div>
        <div className="col-span-2">
          <dt className="text-[11px] uppercase tracking-[0.16em] text-sidebar-foreground/50">
            Verified domain
          </dt>
          <dd className="mt-1.5 inline-flex items-center gap-1.5 rounded-md border border-white/10 bg-white/[0.04] px-2 py-1 font-mono text-xs text-white/85">
            <ShieldCheck className="h-3.5 w-3.5 text-primary-glow" />
            {institution.domain}
            <span className="text-sidebar-foreground/40">·</span>
            <span className="text-sidebar-foreground/60">
              {institution.code}
            </span>
          </dd>
        </div>
      </dl>
    </div>
  );
}

/** The calm platform identity shown until an institution is chosen. */
function PlatformIdentity() {
  return (
    <div className="animate-in fade-in duration-500">
      <p className="text-[11px] font-medium uppercase tracking-[0.22em] text-sidebar-foreground/55">
        Institutional sign-in
      </p>
      <h2 className="mt-4 font-serif text-4xl xl:text-[2.75rem] leading-[1.1] tracking-tight text-white text-balance">
        One quiet doorway to every campus.
      </h2>
      <p className="mt-5 max-w-md text-sm leading-relaxed text-sidebar-foreground/70 text-pretty">
        Find your institution, then sign in with the account it issued you:
        attendance, timetables, results and records, all in one place.
      </p>

      <ul className="mt-10 max-w-md space-y-3.5 border-t border-white/10 pt-6 text-sm text-sidebar-foreground/75">
        <li className="flex items-start gap-3">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-primary-glow" />
          Your account belongs to your institution, and sign-in never crosses
          into another.
        </li>
        <li className="flex items-start gap-3">
          <KeyRound className="mt-0.5 h-4 w-4 shrink-0 text-primary-glow" />
          Credentials are issued and reset by your institution's administrators.
        </li>
      </ul>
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
    <aside className="relative hidden lg:flex lg:w-[42%] flex-col justify-between overflow-hidden border-r border-sidebar-border bg-sidebar p-10 xl:p-14 text-sidebar-foreground">
      {/* Atmosphere: two soft light pools and a faint dot grid */}
      <div aria-hidden="true" className="pointer-events-none absolute inset-0">
        <div className="absolute -left-40 -top-40 h-[28rem] w-[28rem] rounded-full bg-primary-glow/15 blur-3xl" />
        <div className="absolute -bottom-48 -right-32 h-[32rem] w-[32rem] rounded-full bg-sidebar-primary/10 blur-3xl" />
        <div
          className="absolute inset-0 opacity-[0.05]"
          style={{
            backgroundImage:
              "radial-gradient(circle at 1px 1px, currentColor 1px, transparent 0)",
            backgroundSize: "24px 24px",
            maskImage:
              "radial-gradient(ellipse at 30% 40%, black 30%, transparent 75%)",
          }}
        />
      </div>

      <header className="relative z-10 flex items-center gap-3">
        {institution ? (
          <InstitutionAvatar institution={institution} size="md" />
        ) : (
          <PlatformCrest className="h-11 w-11" />
        )}
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold tracking-wide text-white">
            {institution?.shortName ?? PLATFORM_NAME}
          </p>
          <p className="text-[11px] text-sidebar-foreground/55">
            {institution ? `${PLATFORM_NAME} portal` : "Institution management"}
          </p>
        </div>
      </header>

      <div className="relative z-10 my-auto py-12">
        {institution ? (
          // Keyed, so switching institutions replays the entrance
          <InstitutionIdentity key={institution.id} institution={institution} />
        ) : (
          <PlatformIdentity />
        )}
      </div>

      <footer className="relative z-10 flex items-center justify-between border-t border-white/10 pt-5 text-[11px] text-sidebar-foreground/50">
        <span>
          © {new Date().getFullYear()} {PLATFORM_NAME}
        </span>
        <span className="flex items-center gap-1.5">
          <Lock className="h-3 w-3" />
          Institution-scoped sign-in
        </span>
      </footer>
    </aside>
  );
});

/** Compact brand header shown above the form on screens without the showcase column. */
export const MobileBrand = memo(function MobileBrand({
  institution,
}: {
  institution?: Institution;
}) {
  return (
    <div className="mb-8 flex items-center gap-3 lg:hidden">
      {institution ? (
        <InstitutionAvatar institution={institution} size="sm" />
      ) : (
        <PlatformCrest className="h-9 w-9" />
      )}
      <div className="min-w-0">
        <p className="truncate text-sm font-semibold text-foreground">
          {getBrandName(institution)}
        </p>
        <p className="text-[11px] text-muted-foreground">
          {institution
            ? `${institution.campus}, ${institution.city}`
            : "Institution management"}
        </p>
      </div>
    </div>
  );
});
