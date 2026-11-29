import { createElement } from "react";
import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

/** Shared by the web dialogs and the native About panel's bundled credits. */
export function ReleaseMarkdown({ notes, version, textOnlyImages = false }: {
  notes: string; version: string; textOnlyImages?: boolean;
}) {
  const base = `https://github.com/rxtech-lab/ai-grader/blob/${encodeURIComponent(version || "main")}/`;
  const webURL = (value: string | undefined, relativeTo: string) => {
    const url = value && URL.canParse(value, relativeTo) ? new URL(value, relativeTo) : undefined;
    return url && ["https:", "http:"].includes(url.protocol) && !url.username && !url.password ? url.href : undefined;
  };
  const components: Components = {
    a: ({ href, children, title }) => {
      const url = webURL(href, base);
      return url ? createElement("a", { href: url, title, target: "_blank", rel: "noopener noreferrer" }, children) : children;
    },
    img: ({ src, alt, title }) => {
      const url = webURL(typeof src === "string" ? src : undefined, base.replace("/blob/", "/raw/"));
      return url && !textOnlyImages
        ? createElement("img", { src: url, alt: alt || "", title, loading: "lazy", referrerPolicy: "no-referrer" }) : alt || "";
    },
  };
  return createElement(Markdown, { remarkPlugins: [remarkGfm], skipHtml: true, components }, notes);
}
