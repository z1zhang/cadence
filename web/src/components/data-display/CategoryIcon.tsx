import type { LucideIcon } from "lucide-react";
import {
  Award,
  Bell,
  Book,
  Box,
  Briefcase,
  Camera,
  ChartColumn,
  Circle,
  Cloud,
  Code,
  Coffee,
  CreditCard,
  Database,
  Download,
  Film,
  Folder,
  Gamepad2,
  Gift,
  Globe,
  Headphones,
  Heart,
  Home,
  Layers,
  Laptop,
  Link,
  Lock,
  Mail,
  Map as MapIcon,
  Mic,
  Monitor,
  Music,
  Package,
  Palette,
  Phone,
  Plug,
  Printer,
  Rocket,
  Server,
  Settings,
  Shield,
  ShoppingBag,
  Smartphone,
  Sparkles,
  Star,
  Tablet,
  Tag,
  Ticket,
  Timer,
  Tv,
  Video,
  Wallet,
  Wifi,
  Wrench,
  Zap,
} from "lucide-react";

/**
 * Curated set of category icons. Kept as an explicit list (rather than
 * lucide's dynamic `icons` map) so the bundle only carries the ones the
 * picker can actually offer.
 *
 * The values are what the API stores in category.icon; the seeded
 * categories use code/cloud/server/globe/sparkles/film/briefcase/
 * database/circle.
 */
export const CATEGORY_ICONS: { name: string; Icon: LucideIcon }[] = [
  { name: "code", Icon: Code },
  { name: "cloud", Icon: Cloud },
  { name: "server", Icon: Server },
  { name: "database", Icon: Database },
  { name: "globe", Icon: Globe },
  { name: "sparkles", Icon: Sparkles },
  { name: "film", Icon: Film },
  { name: "music", Icon: Music },
  { name: "tv", Icon: Tv },
  { name: "video", Icon: Video },
  { name: "gamepad", Icon: Gamepad2 },
  { name: "briefcase", Icon: Briefcase },
  { name: "chart", Icon: ChartColumn },
  { name: "layers", Icon: Layers },
  { name: "folder", Icon: Folder },
  { name: "book", Icon: Book },
  { name: "palette", Icon: Palette },
  { name: "camera", Icon: Camera },
  { name: "mic", Icon: Mic },
  { name: "headphones", Icon: Headphones },
  { name: "mail", Icon: Mail },
  { name: "phone", Icon: Phone },
  { name: "laptop", Icon: Laptop },
  { name: "tablet", Icon: Tablet },
  { name: "plug", Icon: Plug },
  { name: "smartphone", Icon: Smartphone },
  { name: "monitor", Icon: Monitor },
  { name: "printer", Icon: Printer },
  { name: "wifi", Icon: Wifi },
  { name: "shield", Icon: Shield },
  { name: "lock", Icon: Lock },
  { name: "link", Icon: Link },
  { name: "home", Icon: Home },
  { name: "map", Icon: MapIcon },
  { name: "wallet", Icon: Wallet },
  { name: "credit-card", Icon: CreditCard },
  { name: "shopping-bag", Icon: ShoppingBag },
  { name: "gift", Icon: Gift },
  { name: "package", Icon: Package },
  { name: "box", Icon: Box },
  { name: "layers-2", Icon: Layers },
  { name: "rocket", Icon: Rocket },
  { name: "zap", Icon: Zap },
  { name: "star", Icon: Star },
  { name: "heart", Icon: Heart },
  { name: "award", Icon: Award },
  { name: "ticket", Icon: Ticket },
  { name: "timer", Icon: Timer },
  { name: "bell", Icon: Bell },
  { name: "download", Icon: Download },
  { name: "wrench", Icon: Wrench },
  { name: "settings", Icon: Settings },
  { name: "coffee", Icon: Coffee },
  { name: "circle", Icon: Circle },
];

const BY_NAME = new Map(CATEGORY_ICONS.map(({ name, Icon }) => [name, Icon]));

/** Icon for a stored category.icon value; unknown/empty falls back to a tag. */
export function CategoryIcon({
  name,
  className,
}: {
  name?: string | null;
  className?: string;
}) {
  const Icon = (name ? BY_NAME.get(name) : undefined) ?? Tag;
  return <Icon className={className} aria-hidden />;
}
