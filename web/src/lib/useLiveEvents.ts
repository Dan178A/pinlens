"use client";

// Hook de conexión WebSocket con reconexión exponencial.
//
// El servidor difunde eventos (photo_ready, pin_updated, ...). Si la conexión cae
// —por un reinicio del backend o por la red— el hook reintenta solo, con espera
// creciente hasta un máximo, y expone el estado para mostrarlo en la interfaz.

import { useEffect, useRef, useState } from "react";

import { websocketUrl } from "./api";
import type { LiveEvent } from "./types";

const BASE_RETRY_MS = 500;
const MAX_RETRY_MS = 10_000;

export function useLiveEvents(onEvent: (event: LiveEvent) => void): { connected: boolean } {
  const [connected, setConnected] = useState(false);
  const handlerRef = useRef(onEvent);
  handlerRef.current = onEvent;

  useEffect(() => {
    let cancelled = false;
    let socket: WebSocket | null = null;
    let retry = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const connect = () => {
      if (cancelled) return;
      socket = new WebSocket(websocketUrl());

      socket.onopen = () => {
        if (cancelled) {
          socket?.close();
          return;
        }
        retry = 0;
        setConnected(true);
      };

      socket.onmessage = (message: MessageEvent<string>) => {
        try {
          const event = JSON.parse(message.data) as LiveEvent;
          handlerRef.current(event);
        } catch {
          // Un mensaje no JSON se ignora: el canal es solo de eventos del servidor.
        }
      };

      socket.onerror = () => {
        socket?.close();
      };

      socket.onclose = () => {
        setConnected(false);
        if (cancelled) return;
        const delay = Math.min(MAX_RETRY_MS, BASE_RETRY_MS * 2 ** retry);
        retry += 1;
        timer = setTimeout(connect, delay);
      };
    };

    connect();

    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
      socket?.close();
    };
  }, []);

  return { connected };
}
