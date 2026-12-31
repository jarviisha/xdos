import type { ComponentProps } from 'react'
import { Link } from 'react-router-dom'

type Props = Omit<ComponentProps<'a'>, 'href'> & { href?: string }

// Every link the design system renders goes through the router, so a click
// on a nav item changes the page without reloading the app. An absolute
// or external href keeps the plain anchor the browser expects.
export function RouterLink({ href = '', ...rest }: Props) {
  const external = /^[a-z]+:/i.test(href) || href.startsWith('//')
  if (external) return <a href={href} {...rest} />
  return <Link to={href} {...rest} />
}
