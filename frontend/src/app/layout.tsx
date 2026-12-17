import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "WarmRoute — Madhapur Pedestrian Navigation",
  description:
    "Multi-factor, safety-aware pedestrian navigation recommendations for Madhapur, Hyderabad.",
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
