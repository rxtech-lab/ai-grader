import * as XLSX from "xlsx";
import { Exporter } from "./base-exporter";

/**
 * Excel (.xlsx) file exporter
 */
export class ExcelExporter extends Exporter {
  getExtension(): string {
    return "xlsx";
  }

  async export(filePath: string): Promise<string> {
    const headers = this.getHeaders();
    const data: (string | number)[][] = [headers];

    for (const row of this.rows) {
      data.push(this.rowToValues(row));
    }

    // Create workbook and worksheet
    const workbook = XLSX.utils.book_new();
    const worksheet = XLSX.utils.aoa_to_sheet(data);

    // Set column widths for better readability
    const columnWidths = headers.map((header) => ({
      wch: Math.max(header.length, 12),
    }));
    worksheet["!cols"] = columnWidths;

    // Add worksheet to workbook
    XLSX.utils.book_append_sheet(workbook, worksheet, "Grades");

    // Write file
    const buffer = XLSX.write(workbook, { type: "buffer", bookType: "xlsx" });
    await Bun.write(filePath, buffer);

    return filePath;
  }
}
