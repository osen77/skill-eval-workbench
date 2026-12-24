import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

const twMerge = extendTailwindMerge({
  extend: {
    classGroups: {
      "border-w": ["border-hairline"],
      "border-w-t": ["border-t-hairline"],
      "border-w-r": ["border-r-hairline"],
      "border-w-b": ["border-b-hairline"],
      "border-w-l": ["border-l-hairline"],
    },
  },
});

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
