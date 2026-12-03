// Query keys of the share window's queries (TanStack Query, #271); the client
// is SharesProvider's, one per account.
export const sharesListKey = ["shares", "list"] as const;
export const threadKey = (shareId: string, recipientId: string) => ["shares", "thread", shareId, recipientId] as const;
