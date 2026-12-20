/**
 * One-way bridge from the contest/library page to the chat composer.
 *
 * The library page never sends a message; it only queues a statement and
 * material selection. The composer consumes the queue and, when a session
 * exists (or is created on send), attaches the library files through the core
 * uploads API before the operator presses send.
 */

export interface LibraryDraftItem {
  id: string;
  challengeId: string;
  title: string;
  text: string;
  files: string[];
  sessionId?: string;
  attachments?: Array<{ id: string; name: string; original_name?: string; size: number; path: string; sha256?: string }>;
  createdAt: number;
}

const STORAGE_KEY = "cobble.library.queue";
export const LIBRARY_DRAFT_EVENT = "cobble:library-draft";

function readQueue(): LibraryDraftItem[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw) as unknown;
    return Array.isArray(parsed) ? (parsed as LibraryDraftItem[]) : [];
  } catch {
    return [];
  }
}

function writeQueue(items: LibraryDraftItem[]): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(items.slice(-20)));
  } catch {
    // The event still lets a mounted composer consume the item.
  }
}

export function queueLibraryDraft(item: Omit<LibraryDraftItem, "id" | "createdAt">): LibraryDraftItem {
  const entry: LibraryDraftItem = { ...item, id: `libdraft-${Date.now()}-${Math.random().toString(16).slice(2)}`, createdAt: Date.now() };
  const queue = readQueue();
  queue.push(entry);
  writeQueue(queue);
  window.dispatchEvent(new CustomEvent(LIBRARY_DRAFT_EVENT, { detail: entry }));
  return entry;
}

export function peekLibraryDrafts(sessionId: string): LibraryDraftItem[] {
  const items = readQueue();
  return items.filter(item => !item.sessionId || item.sessionId === sessionId);
}

export function consumeLibraryDraft(id: string): void {
  writeQueue(readQueue().filter(item => item.id !== id));
}

export function clearLibraryDrafts(): void {
  writeQueue([]);
}
