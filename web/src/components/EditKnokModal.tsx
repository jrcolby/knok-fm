import { useState } from "react";
import type { FormEvent } from "react";
import { Modal } from "./Modal";
import type { KnokDto, UpdateKnokRequest } from "../api/types";

interface EditKnokModalProps {
  onClose: () => void;
  onConfirm: (changes: UpdateKnokRequest) => Promise<void>;
  knok: KnokDto;
}

const inputClass =
  "w-full px-3 py-2 rounded bg-stone-800 text-white border border-stone-700 focus:border-knok-accent focus:outline-none";

// Mount only while open so the fields always start from the current knok
export function EditKnokModal({ onClose, onConfirm, knok }: EditKnokModalProps) {
  const current = {
    title: knok.title,
    description: knok.metadata?.description ?? "",
    image: knok.metadata?.image ?? "",
  };
  const [form, setForm] = useState(current);
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState("");

  const set = (field: keyof typeof form) => (value: string) =>
    setForm((f) => ({ ...f, [field]: value }));

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();

    // Only send what changed: saved fields stop auto-updating
    const changes: UpdateKnokRequest = {};
    for (const field of ["title", "description", "image"] as const) {
      const value = form[field].trim();
      if (value !== current[field].trim()) changes[field] = value;
    }
    if (Object.keys(changes).length === 0) {
      onClose();
      return;
    }

    setIsSaving(true);
    setError("");
    try {
      await onConfirm(changes);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save");
      setIsSaving(false);
    }
  };

  return (
    <Modal isOpen onClose={onClose} title="Edit Knok">
      <form onSubmit={handleSubmit} className="space-y-4">
        <label className="block text-sm text-stone-300">
          Title
          <input
            className={`${inputClass} mt-1`}
            value={form.title}
            onChange={(e) => set("title")(e.target.value)}
            maxLength={500}
            required
            autoFocus
          />
        </label>
        <label className="block text-sm text-stone-300">
          Description
          <textarea
            className={`${inputClass} mt-1`}
            rows={4}
            value={form.description}
            onChange={(e) => set("description")(e.target.value)}
            maxLength={5000}
          />
        </label>
        <label className="block text-sm text-stone-300">
          Thumbnail URL
          <input
            className={`${inputClass} mt-1`}
            type="url"
            placeholder="https://…"
            value={form.image}
            onChange={(e) => set("image")(e.target.value)}
          />
        </label>
        {form.image && (
          <img
            key={form.image}
            src={form.image}
            alt="Thumbnail preview"
            className="h-24 w-24 rounded object-cover bg-stone-800"
          />
        )}
        <p className="text-xs text-stone-400">
          Edited fields are kept when metadata is refreshed. Clear the
          description or thumbnail to let the next refresh fill it in.
        </p>

        {error && <p className="text-red-500 text-sm">{error}</p>}

        <div className="flex gap-3 justify-end">
          <button
            type="button"
            onClick={onClose}
            disabled={isSaving}
            className="px-4 py-2 bg-stone-700 hover:bg-stone-600 text-white rounded transition-colors disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={isSaving}
            className="px-4 py-2 bg-knok-accent hover:bg-knok-accent/80 text-knok-bg font-medium rounded transition-colors disabled:opacity-50"
          >
            {isSaving ? "Saving..." : "Save"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
