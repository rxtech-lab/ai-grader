import z from "zod";
import { homeworkSchema } from "./schema";

export const generateSchemaForHomeworkSpec = () => {
  const jsonSchema = z.toJSONSchema(homeworkSchema);
  // write the json schema to a file
  Bun.write("homework_schema.json", JSON.stringify(jsonSchema, null, 2));
};

generateSchemaForHomeworkSpec();
