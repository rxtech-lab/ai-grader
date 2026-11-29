export function annotatedPDF(library: {PDFDocument:unknown; PDFHexString:unknown}, bytes:ArrayBuffer, marks:readonly {mark:unknown; title:string; feedback?:string}[]):Promise<Uint8Array>;
