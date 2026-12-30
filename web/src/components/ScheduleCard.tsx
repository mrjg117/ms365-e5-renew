import { useCallback, useEffect, useState } from "react";
import { WarningCircleIcon } from "@phosphor-icons/react/dist/csr/WarningCircle";
import { Banner } from "@cloudflare/kumo/components/banner";
import { Button } from "@cloudflare/kumo/components/button";
import { Input } from "@cloudflare/kumo/components/input";
import { LayerCard } from "@cloudflare/kumo/components/layer-card";
import { SkeletonLine } from "@cloudflare/kumo/components/loader";
import { useKumoToastManager } from "@cloudflare/kumo/components/toast";
import { ApiError, api } from "../api/client";
import type { Schedule, ScheduleResponse, ScheduleUpdate } from "../api/types";
import { useI18n } from "../i18n";
import { formatApiError } from "../i18n/errors";

type Field = keyof Schedule;
const FIELDS: readonly Field[] = [
  "interval_min",
  "interval_max",
  "resume_after",
  "concurrency",
];

/** The typed value, or null when it is not a whole number in range. */
function parseField(text: string, min: number, max: number): number | null {
  if (!/^\d+$/.test(text.trim())) return null;
  const n = Number(text.trim());
  return n >= min && n <= max ? n : null;
}

interface ScheduleCardProps {
  onUnauthorized: (err: ApiError) => void;
  /** Called when the draft starts or stops differing from the saved values. */
  onDirtyChange?: (dirty: boolean) => void;
}

/** Runtime scheduling settings. Defaults and bounds come from the API. */
export function ScheduleCard({ onUnauthorized, onDirtyChange }: ScheduleCardProps) {
  const { locale, m } = useI18n();
  const toasts = useKumoToastManager();
  const [data, setData] = useState<ScheduleResponse | null>(null);
  const [error, setError] = useState<unknown>(null);

  const load = useCallback(
    async (signal?: AbortSignal) => {
      setError(null);
      try {
        setData(await api.getSchedule(signal));
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") return;
        if (err instanceof ApiError && err.status === 401) {
          onUnauthorized(err);
          return;
        }
        setError(err);
      }
    },
    [onUnauthorized],
  );

  // Loaded once per mount; the settings dialog mounts it on every open.
  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  async function save(update: ScheduleUpdate): Promise<boolean> {
    try {
      setData(await api.updateSchedule(update));
      toasts.add({ variant: "success", title: m.schedule.savedToast });
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        onUnauthorized(err);
      } else {
        toasts.add({
          variant: "error",
          title: m.schedule.saveFailed,
          description: formatApiError(err, locale),
        });
      }
      return false;
    }
  }

  return (
    <LayerCard>
      <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold text-kumo-strong">{m.schedule.heading}</h2>
        <span className="text-xs text-kumo-subtle">{m.schedule.subtitle}</span>
      </LayerCard.Secondary>
      <LayerCard.Primary className="grid gap-5">
        <p className="text-sm text-kumo-subtle">{m.schedule.intro}</p>
        {data ? (
          <ScheduleFields
            key={FIELDS.map((f) => data[f]).join("/")}
            saved={data}
            onSave={save}
            onDirtyChange={onDirtyChange}
          />
        ) : error !== null ? (
          <Banner
            variant="error"
            icon={<WarningCircleIcon size={18} weight="fill" />}
            title={m.schedule.cannotLoadTitle}
            description={formatApiError(error, locale, m.schedule.loadFailed)}
            action={<Banner.Action onClick={() => void load()}>{m.common.retry}</Banner.Action>}
          />
        ) : (
          <div className="grid gap-3" aria-busy="true" aria-label={m.schedule.loadingAria}>
            <SkeletonLine />
            <SkeletonLine />
            <SkeletonLine />
            <SkeletonLine />
          </div>
        )}
      </LayerCard.Primary>
    </LayerCard>
  );
}

interface ScheduleFieldsProps {
  saved: ScheduleResponse;
  onSave: (update: ScheduleUpdate) => Promise<boolean>;
  onDirtyChange?: (dirty: boolean) => void;
}

function ScheduleFields({ saved, onSave, onDirtyChange }: ScheduleFieldsProps) {
  const { m } = useI18n();
  const [draft, setDraft] = useState<Record<Field, string>>(() => ({
    interval_min: String(saved.interval_min),
    interval_max: String(saved.interval_max),
    resume_after: String(saved.resume_after),
    concurrency: String(saved.concurrency),
  }));
  const [saving, setSaving] = useState(false);

  const parsed = {
    interval_min: parseField(draft.interval_min, saved.min.interval_min, saved.max.interval_min),
    interval_max: parseField(draft.interval_max, saved.min.interval_max, saved.max.interval_max),
    resume_after: parseField(draft.resume_after, saved.min.resume_after, saved.max.resume_after),
    concurrency: parseField(draft.concurrency, saved.min.concurrency, saved.max.concurrency),
  };
  const update: ScheduleUpdate = {};
  for (const f of FIELDS) {
    if (draft[f].trim() !== String(saved[f])) update[f] = parsed[f];
  }
  const dirty = Object.keys(update).length > 0;
  const outOfRange = FIELDS.some((f) => parsed[f] === null);
  const maxTooSmall =
    parsed.interval_min !== null &&
    parsed.interval_max !== null &&
    parsed.interval_max <= parsed.interval_min;
  const invalid = outOfRange || maxTooSmall;

  useEffect(() => {
    onDirtyChange?.(dirty);
  }, [dirty, onDirtyChange]);
  // A remount after a save starts clean; tell the dialog when this unmounts.
  useEffect(() => () => onDirtyChange?.(false), [onDirtyChange]);

  async function handleSave() {
    setSaving(true);
    try {
      await onSave(update);
    } finally {
      setSaving(false);
    }
  }

  const labels: Record<Field, { label: string; desc: string }> = {
    interval_min: {
      label: m.schedule.intervalMinLabel,
      desc: m.schedule.intervalMinDesc(
        saved.min.interval_min,
        saved.max.interval_min,
        saved.defaults.interval_min,
      ),
    },
    interval_max: {
      label: m.schedule.intervalMaxLabel,
      desc: m.schedule.intervalMaxDesc(
        saved.min.interval_max,
        saved.max.interval_max,
        saved.defaults.interval_max,
      ),
    },
    resume_after: {
      label: m.schedule.resumeAfterLabel,
      desc: m.schedule.resumeAfterDesc(
        saved.min.resume_after,
        saved.max.resume_after,
        saved.defaults.resume_after,
      ),
    },
    concurrency: {
      label: m.schedule.concurrencyLabel,
      desc: m.schedule.concurrencyDesc(
        saved.min.concurrency,
        saved.max.concurrency,
        saved.defaults.concurrency,
      ),
    },
  };

  return (
    <>
      <div className="grid gap-4 sm:grid-cols-2">
        {FIELDS.map((f) => (
          <Input
            key={f}
            label={labels[f].label}
            description={labels[f].desc}
            inputMode="numeric"
            autoComplete="off"
            value={draft[f]}
            disabled={saving}
            onChange={(e) => setDraft((d) => ({ ...d, [f]: e.target.value }))}
            error={
              parsed[f] === null
                ? { message: m.schedule.outOfRange(saved.min[f], saved.max[f]), match: true as const }
                : f === "interval_max" && maxTooSmall
                  ? { message: m.schedule.maxMustExceedMin, match: true as const }
                  : undefined
            }
          />
        ))}
      </div>
      {/* Shown only while the draft differs, so the dialog has one Save button at rest. */}
      {dirty && (
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Button
            variant="ghost"
            disabled={saving}
            onClick={() =>
              setDraft({
                interval_min: String(saved.interval_min),
                interval_max: String(saved.interval_max),
                resume_after: String(saved.resume_after),
                concurrency: String(saved.concurrency),
              })
            }
          >
            {m.schedule.discard}
          </Button>
          <Button
            variant="primary"
            loading={saving}
            disabled={invalid}
            onClick={() => void handleSave()}
          >
            {m.schedule.save}
          </Button>
        </div>
      )}
    </>
  );
}
