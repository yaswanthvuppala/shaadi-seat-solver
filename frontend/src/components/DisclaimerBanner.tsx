import { AlertTriangle } from "lucide-react";
import { DISCLAIMER_TEXT } from "@/lib/constants";

interface DisclaimerBannerProps {
  reportsAvailable?: boolean;
  weatherAvailable?: boolean;
  weatherStatus?: string;
}

export function DisclaimerBanner({
  reportsAvailable = true,
  weatherAvailable = true,
  weatherStatus,
}: DisclaimerBannerProps) {
  const showFallbackNote =
    !reportsAvailable || (!weatherAvailable && weatherStatus === "unavailable");

  return (
    <div
      role="note"
      aria-label="Safety disclaimer"
      className="rounded-xl border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs leading-relaxed text-amber-100"
    >
      <div className="flex items-start gap-2">
        <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" aria-hidden="true" />
        <div>
          <p className="font-medium text-amber-200">{DISCLAIMER_TEXT}</p>
          {showFallbackNote && (
            <p className="mt-1 text-[11px] text-amber-200/80">
              {!reportsAvailable && "Community reports are temporarily unavailable. "}
              {!weatherAvailable &&
                weatherStatus === "unavailable" &&
                "Live weather is unavailable; neutral weather cost applied."}
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
