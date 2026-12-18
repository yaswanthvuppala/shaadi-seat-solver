import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "WarmRoute — Pedestrian Navigation",
  description:
    "Safety-aware pedestrian navigation recommendations for supported Indian cities.",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en">
      <body className="min-h-screen bg-slate-950 text-slate-100 antialiased">
        {children}
      </body>
    </html>
  );
}
