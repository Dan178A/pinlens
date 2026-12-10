import type { Metadata } from "next";
import type { ReactNode } from "react";
import "./globals.css";

export const metadata: Metadata = {
  title: "PinLens — evidencia fotográfica sobre planos",
  description:
    "Ancla fotos a coordenadas normalizadas sobre un plano 2D, con ingesta en vivo e historial comparativo por punto.",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="es">
      <body>{children}</body>
    </html>
  );
}
