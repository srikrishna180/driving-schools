/** Shapes the Go API returns. Hand-written rather than generated: the API
 *  is small and in the same repo, so a drifting type is caught by `tsc`
 *  in the same change that moves the handler. */
export type Site = {
  name: string;
  tagline: string;
  description: string;
  phone: string;
  phoneDigits: string;
  email: string;
  suburb: string;
  region: string;
  facebook: string;
  youtube: string;
  timezone: string;
  hero: { kicker: string; title: string; body: string; image: string; video: string };
  features: { Title: string; Body: string }[];
  services: { Title: string; Body: string; Href: string }[];
  instructors: { Name: string; Kind: string }[];
  hours: { Day: string; Hours: string }[];
  suburbs: string[];
  rating: number;
  reviews: number;
};

export type Viewer = {
  signedIn: boolean;
  name?: string;
  email?: string;
  role?: "owner" | "instructor" | "customer";
  credit?: number;
};

export type Package = {
  slug: string;
  name: string;
  price: number;
  creditValue: number;
  saving: number;
  blurb: string;
  includes: string[];
  note?: string;
};

export type Testimonial = { Name: string; Rating: number; Text: string };

export type Video = {
  ID: string;
  Title: string;
  Description: string;
  Category: string;
  thumb: string;
  watch: string;
};

export type LessonPrice = { name: string; price: number; from: boolean };

export type Terms = {
  noticeWindow: number;
  tiers: { withinHours: number; fee: string }[];
};
