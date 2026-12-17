export default function HomePage() {
  return (
    <main className="mx-auto flex min-h-screen max-w-3xl flex-col justify-center gap-4 px-6 py-16">
      <span className="inline-flex w-fit rounded-full border border-amber-500/30 bg-amber-500/10 px-3 py-1 text-xs font-medium text-amber-300">
        Phase 1 Scaffold
      </span>
      <h1 className="text-4xl font-semibold tracking-tight text-white">
        WarmRoute
      </h1>
      <p className="text-base leading-relaxed text-slate-300">
        Multi-factor, safety-aware pedestrian navigation recommendations for
        Madhapur, Hyderabad. Map visualization and routing controls will be
        integrated in upcoming phases.
      </p>
    </main>
  );
}
