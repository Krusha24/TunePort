export type Source = {
  id: string
  title: string
  artist: string
  album: string
  coverUri?: string
  available?: boolean
  durationMs: number
  order: number
}
export type Settings = {
  SessionOnly: boolean
  KeepDuplicates: boolean
  ClientID: string
  Mode: string
  Budget: number
  Catalogs: boolean
  Manual: boolean
  Wait: boolean
}
export type Collection = { ID: string; Tracks: Source[]; Selected: number[] | null; Recovered: boolean; SelectionLost: boolean }
export type DataKind = 'collection' | 'cache' | 'covers' | 'history' | 'decisions'
export type DataUsage = {
  CollectionBytes: number
  Covers: number
  CoverBytes: number
  Cached: number
  CacheBytes: number
  Entries: number
  Unindexed: number
  HistoryBytes: number
  Decisions: number
  SearchAfter: string
}
export type Transfer = {
  When: string; Added: string[] | null; Existing: number; Removed: number
  Superseded?: number; Pending?: string[]; Removing?: boolean; Unverified?: string[]
}
export type LocalEntry = {
  ID: string; Kind: 'job' | 'copy' | 'review'; When: string; Title: string
  Total: number; Complete: number; Links: number
}
export type SavedReview = {
  ID: string; SearchAfter: string
  Source: Source[] | null; Rows: Result[] | null; Choices: string[] | null
  Marks?: ReviewMark[] | null
  Duplicates: boolean; Resume: boolean; Mode: string; Catalogs: boolean; Manual: boolean
}
export type ReviewMark = '' | 'skip' | 'legacy' | 'bulk' | 'last' | 'lastLegacy'
export type Candidate = {
  origin?: string
  track: {
    id: string
    name: string
    artists: { name: string }[]
    duration_ms: number
    album: { name: string; release_date?: string }
  }
  rating: { Reasons: string[] | null }
}
export type Result = {
  chartsChecked?: boolean
  source: Source
  status: string
  candidates: Candidate[] | null
  unavailable?: Candidate[]
  pending?: boolean
  note?: string
}
export type SearchState = {
  ReviewID?: string
  Choices?: string[] | null
  Marks?: ReviewMark[] | null
  JobID?: string
  saved?: Omit<SavedReview, 'Rows' | 'Choices' | 'Duplicates' | 'Marks'>
  Paused?: boolean
  BudgetReached?: boolean
  RetryAt?: string
  offline?: boolean
  Rows: Result[] | null
  Complete: number
  Calls: number
  Hits: number
  Notice: string
}
export type UpdateResult =
  | { Status: 'available'; Version: string }
  | { Status: 'current' | 'unavailable' | 'limited' | 'failed' }

interface Backend {
  CheckForUpdates(current: string): Promise<UpdateResult>
  SetLanguage(language: 'ru' | 'en'): Promise<void>
  Review(src: Source[]): Promise<SavedReview | null>
  FreeSearch(src: Source[]): Promise<SavedReview>
  FindMissing(): Promise<Result[]>
  OpenSearch(index: number, google: boolean): Promise<void>
  PasteTrack(index: number, link: string, reviewID: string): Promise<Candidate>
  Output(kind: string, choices: string[], duplicates: boolean, marks: ReviewMark[]): Promise<string>
  Settings(): Promise<Settings>
  SaveSettings(s: Settings): Promise<void>
  DataUsage(clientID: string): Promise<DataUsage>
  ClearData(kind: DataKind): Promise<void>
  Import(link: string): Promise<Collection | null>
  ImportArchive(password: string, keepRepeats: boolean): Promise<Collection | null>
  LoadCollection(): Promise<Collection | null>
  SaveSelection(id: string, sequence: number, orders: number[]): Promise<void>
  SaveExclusions(id: string, sequence: number, orders: number[]): Promise<void>
  HasSavedLogin(): Promise<boolean>
  CoverURIs(ids: string[]): Promise<Record<string, string>>
  Export(rows: Source[]): Promise<string>
  ExportFree(mode: string, rows: Source[], choices: string[]): Promise<string>
  Connect(id: string): Promise<string>
  RestoreSession(): Promise<string>
  Disconnect(): Promise<void>
  Cancel(): Promise<void>
  Search(src: Source[], s: Settings, resume: string): Promise<SearchState>
  OpenTrack(id: string): Promise<void>
  Transfer(ids: string[]): Promise<Transfer>
  History(): Promise<Transfer[] | null>
  Reconcile(when: string): Promise<Transfer[]>
  LocalHistory(): Promise<LocalEntry[] | null>
  OpenLocal(id: string): Promise<SavedReview>
  CanResume(id: string): Promise<boolean>
  CopyLocal(id: string): Promise<number>
  DeleteLocal(id: string): Promise<void>
  SaveReview(choices: string[], duplicates: boolean, marks: ReviewMark[], reviewID: string): Promise<void>
  Undo(when: string): Promise<void>
}
declare global {
  interface Window {
    go: { main: { App: Backend } }
    runtime: {
      EventsOn: (event: string, fn: (...args: any[]) => void) => () => void
      WindowMinimise(): void
      WindowToggleMaximise(): void
      WindowIsMaximised(): Promise<boolean>
      Quit(): void
      ClipboardGetText(): Promise<string>
      ClipboardSetText(text: string): Promise<boolean>
      BrowserOpenURL(url: string): void
    }
  }
}
export const api = window.go?.main.App
