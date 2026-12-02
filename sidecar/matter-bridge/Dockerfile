# smartria Matter 브리지. arm64(Jetson)와 amd64 모두 빌드된다.

FROM node:22-bookworm-slim AS build
WORKDIR /app
COPY package.json package-lock.json tsconfig.json ./
RUN npm ci --no-audit --no-fund
COPY src ./src
RUN npm run build && npm prune --omit=dev

FROM node:22-bookworm-slim
ENV NODE_ENV=production \
    MATTER_STORAGE=/data
WORKDIR /app
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/dist ./dist
COPY package.json mock-server.mjs ./
# 저장소. 이름 있는 볼륨이면 node 사용자 소유로 만들어진다
RUN mkdir -p /data && chown node:node /data
VOLUME /data
USER node
CMD ["node", "dist/index.js"]
