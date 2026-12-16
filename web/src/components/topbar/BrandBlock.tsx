"use client";

import { ClientLink as Link } from "@/components/ui/ClientLink";
import { useInstanceStore } from "@/stores/instance";

/** 左侧品牌区：仅实例 logo + 实例名；alias 写入 title，不常驻第二行。 */
export function BrandBlock() {
  const logoURL = useInstanceStore((s) => s.logoURL);
  const name = useInstanceStore((s) => s.name);
  const alias = useInstanceStore((s) => s.alias);

  return (
    <span className="shrink-0" title={alias ? `${name} · ${alias}` : name}>
      <Link href="/" className="flex items-center gap-2.5 group">
      <img
        src={logoURL}
        width={32}
        height={32}
        className="w-8 h-8 rounded-lg object-cover"
        alt=""
      />
      <span className="text-[15px] font-semibold text-fg truncate max-w-40">
        {name}
      </span>
      </Link>
    </span>
  );
}
