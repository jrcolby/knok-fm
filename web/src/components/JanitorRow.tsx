import { memo, useState } from "react";
import type { ReactNode } from "react";
import { Pencil, RefreshCw, Trash2 } from "lucide-react";
import type { KnokDto } from "../api/types";
import { useKnokAdmin } from "../hooks/useKnokAdmin";
import { needsFallbackLogo } from "../utils/logoFallback";
import { DeleteKnokModal } from "./DeleteKnokModal";
import { EditKnokModal } from "./EditKnokModal";
import { RefreshKnokModal } from "./RefreshKnokModal";
import { KnockermixSmiley } from "./icons";

function IconButton({
  label,
  onClick,
  children,
  className = "text-stone-400 hover:text-white",
  ...rest
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
  className?: string;
  disabled?: boolean;
  "aria-pressed"?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={label}
      aria-label={label}
      className={`p-1.5 rounded hover:bg-stone-700 transition-colors cursor-pointer disabled:opacity-50 ${className}`}
      {...rest}
    >
      {children}
    </button>
  );
}

function JanitorRowComponent({ knok }: { knok: KnokDto }) {
  const [modal, setModal] = useState<"edit" | "refresh" | "delete" | null>(null);
  const [brokenImage, setBrokenImage] = useState<string | null>(null);
  const [isTagging, setIsTagging] = useState(false);
  const [error, setError] = useState("");
  const { update, refresh, remove } = useKnokAdmin(knok);

  const { image, description } = knok.metadata ?? {};
  const noImage = needsFallbackLogo(image) || brokenImage === image;
  // Extraction falls back to the bare URL when a site has no description
  const noDescription = !description || /^https?:\/\/\S+$/.test(description);
  const close = () => setModal(null);

  const toggleKnockermix = async () => {
    setIsTagging(true);
    setError("");
    try {
      await update({ is_knockermix: !knok.is_knockermix });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update");
    } finally {
      setIsTagging(false);
    }
  };

  return (
    <li className="flex items-center gap-3 px-3 py-1.5 hover:bg-stone-800/60">
      {noImage ? (
        <div
          className="h-9 w-9 flex-shrink-0 rounded border border-dashed border-red-400/70 text-red-400 text-[9px] leading-tight flex items-center justify-center text-center"
          title="Missing or broken thumbnail"
        >
          no img
        </div>
      ) : (
        <img
          src={image}
          alt=""
          loading="lazy"
          onError={() => setBrokenImage(image ?? null)}
          className="h-9 w-9 flex-shrink-0 rounded object-cover"
        />
      )}

      <div className="min-w-0 flex-1">
        <a
          href={knok.url}
          target="_blank"
          rel="noopener noreferrer"
          title={knok.title}
          className="block truncate text-sm text-knok-accent hover:underline"
        >
          {knok.title || "Untitled"}
        </a>
        <p
          className={`truncate text-xs ${
            error || noDescription ? "text-red-400" : "text-stone-400"
          }`}
          title={description}
        >
          {error || (noDescription ? "no description" : description)}
        </p>
      </div>

      <time
        dateTime={knok.posted_at}
        className="hidden sm:block text-xs text-stone-500 tabular-nums"
      >
        {knok.posted_at.slice(0, 10)}
      </time>

      <div className="flex flex-shrink-0">
        <IconButton
          label={knok.is_knockermix ? "Remove knockermix tag" : "Mark as knockermix"}
          onClick={toggleKnockermix}
          disabled={isTagging}
          aria-pressed={knok.is_knockermix}
          className={knok.is_knockermix ? "text-knok-accent" : "text-stone-500 hover:text-white"}
        >
          <KnockermixSmiley className="h-5 w-5" filled={knok.is_knockermix} />
        </IconButton>
        <IconButton label="Edit" onClick={() => setModal("edit")}>
          <Pencil size={16} />
        </IconButton>
        <IconButton label="Refresh metadata" onClick={() => setModal("refresh")}>
          <RefreshCw size={16} />
        </IconButton>
        <IconButton
          label="Delete"
          onClick={() => setModal("delete")}
          className="text-stone-400 hover:text-red-400"
        >
          <Trash2 size={16} />
        </IconButton>
      </div>

      {modal === "edit" && (
        <EditKnokModal onClose={close} onConfirm={update} knok={knok} />
      )}
      {modal === "refresh" && (
        <RefreshKnokModal isOpen onClose={close} onConfirm={refresh} knok={knok} />
      )}
      {modal === "delete" && (
        <DeleteKnokModal isOpen onClose={close} onConfirm={remove} knok={knok} />
      )}
    </li>
  );
}

export const JanitorRow = memo(JanitorRowComponent);
