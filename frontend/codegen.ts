import type { CodegenConfig } from "@graphql-codegen/cli";

const config: CodegenConfig = {
  schema: process.env.GRAPHQL_SCHEMA_URL || "http://localhost:8080/query",
  documents: ["src/**/*.tsx", "src/**/*.ts"],
  ignoreNoDocuments: true,
  generates: {
    "src/gql/generated.ts": {
      plugins: [
        "typescript",
        "typescript-operations",
        "typescript-react-query",
      ],
      config: {
        fetcher: {
          func: "../lib/graphql-client#gqlFetcher",
          isReactHook: false,
        },
        exposeQueryKeys: true,
        exposeFetcher: true,
        strictScalars: true,
        scalars: {
          Time: "string",
        },
      },
    },
  },
};

export default config;
