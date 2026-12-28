import { createContext } from "react";

/** Only the editor inside a daily review uses the restricted annotation endpoint. */
export interface ReviewAnnotation {
  day: string;
  /** Omitted while the source is unavailable or needs the user's review. */
  expectedRevision?: string;
  pending?: boolean;
  onPending?: () => void;
  onConflict: () => void;
  onConfirmed: (memoName: string, day: string) => void;
}

export const ReviewAnnotationContext = createContext<ReviewAnnotation | undefined>(undefined);
