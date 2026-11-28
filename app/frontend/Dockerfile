FROM node:22-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY index.html vite.config.js ./
COPY src ./src
ARG APP_VERSION=dev
RUN VITE_APP_VERSION="$APP_VERSION" npm run build

FROM nginx:alpine
COPY --from=build /src/dist /usr/share/nginx/html
