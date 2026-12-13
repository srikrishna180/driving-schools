# Turning on Google Ads conversion tracking

The code is finished and tested. Nothing here needs a developer — it is
four strings in the environment, and the app picks them up on restart.

Google will not show the Ads dashboard until billing is set up, so the
**account has to be created by whoever is paying for the advertising**,
on their own card. That is the only reason this is not already done.

## Why it should be the owner's account

Ad spend is billed monthly in arrears against whichever payments profile
created the account. An account created on somebody else's personal
profile bills them, and moving it afterwards means transferring the
account or starting again — the conversion history does not follow
easily. Create it once, on the right card.

## Steps

1. Sign in at [ads.google.com](https://ads.google.com) with the Google
   account the business should own long-term, and **Start now**.
2. Work through the campaign wizard to the advertising-goal screen, then
   click the small link at the bottom: **"Not ready for a campaign? Set
   up an account only"**. Do not build a campaign.
3. Confirm **Australia**, **(GMT+10:00) Brisbane Time**, **AUD**. The
   timezone and currency are permanent, and Brisbane matches the app, so
   conversion dates line up with booking dates instead of landing a day
   out.
4. Add billing. Decline the "spend $550, get $550" offer unless the
   business has actually decided to advertise — it is a spend
   commitment with a 60-day clock, not free credit.
5. Goals → Conversions → **New conversion action** → Website →
   `driveacademy.au` → "Add a conversion action manually". Create three:

   | Name | Category | Value | Count |
   |---|---|---|---|
   | Booking paid | Purchase | Use a different value for each conversion | One |
   | Booking made | Purchase | Don't use a value | One |
   | Booking started | Begin checkout | Don't use a value | One |

   **Count: One** on all three — one lesson booked is one conversion,
   not one per page view.

6. For each, open **Tag setup → Use Google Tag Manager**. That panel
   shows the two values plainly: a conversion ID (`AW-…`, the same for
   all three) and a conversion label (different for each).

## Then set these

In the server's environment (`.env.local` in development, the systemd
unit or env file in production):

```
GOOGLE_ADS_ID=AW-…
GOOGLE_ADS_PAID_LABEL=…        # Booking paid
GOOGLE_ADS_BOOKING_LABEL=…     # Booking made
GOOGLE_ADS_STARTED_LABEL=…     # Booking started
```

Restart the server; they are read once at startup. Leave any of them
unset and that funnel step simply reports nothing — the page still works
and the others still fire.

## What happens then

- The tag loads **only after a visitor accepts the cookie banner**.
  Decline, and the script tag is never written into the page at all —
  it is a server-side decision, not a script asked to behave. Many of
  the people booking here are sixteen and seventeen.
- `booking_paid` fires on the receipt, with the real amount in AUD.
- `booking_made` fires once after a booking paid with account credit.
- `booking_started` fires when the payment form loads.
- The booking id goes with each as a de-duplication key, so a refresh is
  not counted as a second sale.

**Optimise campaigns against "Booking paid".** "Booking started" fires
when the payment form loads, so bidding on it buys people who open
checkout and leave.
