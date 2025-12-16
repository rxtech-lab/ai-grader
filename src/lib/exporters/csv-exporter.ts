import { Exporter } from "./base-exporter";

/**
 * CSV file exporter
 */
export class CsvExporter extends Exporter {
  getExtension(): string {
    return "csv";
  }

  async export(filePath: string): Promise<string> {
    const headers = this.getHeaders();
    const lines: string[] = [headers.map((h) => this.escapeCSV(h)).join(",")];

    for (const row of this.rows) {
      const values = this.rowToValues(row);
      lines.push(values.map((v) => this.escapeCSV(v)).join(","));
    }

    const content = lines.join("\n");
    await Bun.write(filePath, content);
    return filePath;
  }

  /**
   * Escape a value for CSV format
   */
  private escapeCSV(value: string | number): string {
    const str = String(value);
    // If the value contains comma, quote, or newline, wrap in quotes and escape existing quotes
    if (str.includes(",") || str.includes('"') || str.includes("\n")) {
      return `"${str.replace(/"/g, '""')}"`;
    }
    return str;
  }
}
