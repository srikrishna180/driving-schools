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

export type Calendar = {
  Date: string;
  MonthLabel: string;
  PrevMonth: string;
  NextMonth: string;
  Days: { Date: string; DayOfMonth: number; InMonth: boolean; Available: boolean }[];
  Times: string[];
};

export type BookingOptions = {
  timezone: string;
  instructors: { ID: string; Name: string; HourlyRate: number }[];
  services: { name: string; minutes: number; price: number }[];
};

export type Quote = {
  instructorId: string;
  instructorName: string;
  minutes: number;
  start: string;
  end: string;
  price: number;
  needsAddress: boolean;
  signedIn: boolean;
  credit: number;
  creditToUse: number;
  dueNow: number;
  savedDetails: boolean;
  name?: string;
  email?: string;
  phone?: string;
  address?: string;
  publishableKey?: string;
};

export type MyBookings = {
  credit: number;
  policy: string;
  upcoming: MyBooking[];
  past: MyBooking[];
};

export type MyBooking = {
  id: string;
  startTime: string;
  price: number;
  status: string;
  address?: string;
  canCancel: boolean;
};

export type CreditLedger = {
  balance: number;
  entries: {
    amount: number;
    note: string;
    nonCash: boolean;
    createdAt: string;
    running: number;
  }[];
};
