"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import { Search } from "lucide-react";
import { searchPlaces } from "@/lib/api";
import type { PlaceMatch } from "@/types/api";

export function PlaceSearchField({
  cityId,
  label,
  onSelect,
}: {
  cityId: string;
  label: string;
  onSelect: (match: PlaceMatch) => void;
}) {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<PlaceMatch[]>([]);
  const [message, setMessage] = useState("");
  const pending = useRef<AbortController | null>(null);

  useEffect(() => () => pending.current?.abort(), []);

  async function handleSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setResults([]);
    setMessage("Searching…");

    try {
      const places = await searchPlaces(cityId, query.trim(), controller.signal);
      if (controller.signal.aborted) return;
      setResults(places);
      setMessage(places.length ? "" : "No matching places in this coverage area.");
    } catch (error) {
      if (!controller.signal.aborted) {
        setMessage(error instanceof Error ? error.message : "Place search is unavailable.");
      }
    }
  }

  return (
    <div className="space-y-1.5">
      <form className="flex gap-2" onSubmit={handleSearch} role="search" aria-label={label}>
        <input
          aria-label={label}
          placeholder={label}
          value={query}
          maxLength={200}
          onChange={(event) => {
            pending.current?.abort();
            setQuery(event.target.value);
            setResults([]);
            setMessage("");
          }}
          className="min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs"
        />
        <button
          type="submit"
          disabled={query.trim().length < 2}
          aria-label={`Search for ${label.toLowerCase()}`}
          className="rounded-lg border border-slate-700 px-2.5 text-teal-300 disabled:opacity-40"
        >
          <Search className="h-4 w-4" aria-hidden="true" />
        </button>
      </form>
      {message && <p className="text-xs text-slate-400" role="status">{message}</p>}
      {results.length > 0 && (
        <ul className="divide-y divide-slate-800 rounded-lg border border-slate-700 bg-slate-950">
          {results.map((result) => (
            <li key={result.place_id}>
              <button
                type="button"
                className="block w-full px-2.5 py-2 text-left text-xs hover:bg-slate-800"
                onClick={() => {
                  onSelect(result);
                  setQuery("");
                  setResults([]);
                }}
              >
                <span className="block font-medium">{result.name}</span>
                {result.address && result.address !== result.name && (
                  <span className="block text-slate-400">{result.address}</span>
                )}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
